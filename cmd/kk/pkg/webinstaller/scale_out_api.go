package webinstaller

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"time"
)

// The server mutex protects the active worker pointer. Server.Close cancels
// its parent context and waits for the worker via the shared task group.
type scaleOutController struct {
	scaleStore
	server *Server
	active string
	cancel context.CancelFunc
	events *eventBuffer
}

func newScaleOutController(s *Server) *scaleOutController {
	a := &scaleOutController{scaleStore: scaleStore{work: s.opts.WorkDir}, server: s}
	if last, err := a.current(); err == nil && last != nil && last.Status == Running {
		if lock, e := AcquireWorkLock(a.work); e == nil {
			last.Interrupt()
			_ = a.save(last)
			lock.Close()
		}
	}
	return a
}
func (a *scaleOutController) routes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/cluster/status", a.status)
	m.HandleFunc("POST /api/v1/scale-out/baseline", a.importBase)
	m.HandleFunc("POST /api/v1/scale-out/validate", a.submit)
	m.HandleFunc("POST /api/v1/scale-out/runs", a.submit)
	m.HandleFunc("GET /api/v1/scale-out/runs/{id}", a.get)
	m.HandleFunc("POST /api/v1/scale-out/runs/{id}/resume", a.submit)
	m.HandleFunc("POST /api/v1/scale-out/runs/{id}/stop", a.stop)
	m.HandleFunc("GET /api/v1/scale-out/runs/{id}/events", a.stream)
	m.HandleFunc("GET /api/v1/scale-out/runs/{id}/steps/{step}/logs", a.logs)
}

func (a *scaleOutController) status(w http.ResponseWriter, r *http.Request) {
	base, _, _ := a.baseline()
	c, err := a.observe(r.Context(), base)
	if err != nil {
		writeJSON(w, 200, map[string]bool{"ready": false})
		return
	}
	if last, e := a.current(); e == nil && last != nil && last.ClusterUID == c.UID {
		if last.Status != Succeeded {
			c.Last = last.ID
			c.ScaleLocked = last.locked()
		}
		if last.Status == Running {
			c.Active = last.ID
		}
	}
	if last, e := a.server.deletion.current(); e == nil && last != nil && last.ClusterUID == c.UID && last.Status != Succeeded && (last.Status == Running || last.locked()) {
		c.LastDelete = last.ID
		c.DeleteLocked = last.locked()
		if last.Status == Running {
			c.ActiveDelete = last.ID
		}
	}
	redact := newRedactor(base)
	c.DefaultSSH.User = redact.line(c.DefaultSSH.User)
	writeJSON(w, 200, c)
}

func decodeScale(r *http.Request, v any) error {
	var raw json.RawMessage
	if err := decodeJSON(r, &raw); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(v)
}
func (a *scaleOutController) importBase(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UID  string `json:"clusterUID"`
		YAML string `json:"yaml"`
	}
	if decodeScale(r, &req) != nil || req.UID == "" {
		writeError(w, 400, "invalid_config")
		return
	}
	lock, err := AcquireWorkLock(a.work)
	if err != nil {
		writeError(w, 409, "workdir_locked")
		return
	}
	defer lock.Close()
	if a.server.deletion.blocked(w) {
		return
	}
	if base, _, e := a.baseline(); e != nil || base != nil {
		writeError(w, 409, "scale_locked")
		return
	}
	cfg, err := ParseConfig([]byte(req.YAML))
	if err != nil {
		writeInvalidConfig(w, invalidField("yaml", "invalid_yaml"))
		return
	}
	c, err := a.observe(r.Context(), cfg)
	if err != nil {
		writeError(w, 409, "scale_identity")
		return
	}
	if err = c.matches(cfg, req.UID); err != nil {
		writeInvalidConfig(w, err)
		return
	}
	if err = atomicPrivateFile(a.path("baseline.yaml"), cfg.YAML); err != nil {
		writeError(w, 500, "state_unavailable")
		return
	}
	writeJSON(w, 200, map[string]bool{"hasBaseline": true})
}

func emptyResume(w http.ResponseWriter, r *http.Request, code string) bool {
	hasBody := r.ContentLength > 0
	if r.ContentLength < 0 {
		var first [1]byte
		n, err := io.ReadFull(r.Body, first[:])
		if err != nil && err != io.EOF {
			writeError(w, 400, "invalid_config")
			return false
		}
		hasBody = n > 0
	}
	if hasBody {
		writeError(w, 409, code)
	}
	return !hasBody
}

func (a *scaleOutController) submit(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req scaleRequest
	if id == "" && decodeScale(r, &req) != nil {
		writeError(w, 400, "invalid_config")
		return
	}
	if id != "" && !emptyResume(w, r, "scale_locked") {
		return
	}
	lock, err := AcquireWorkLock(a.work)
	if err != nil {
		writeError(w, 409, "workdir_locked")
		return
	}
	started := false
	defer func() {
		if !started {
			lock.Close()
		}
	}()
	if a.server.deletion.blocked(w) {
		return
	}
	base, draft, err := a.baseline()
	if err != nil || base == nil {
		writeError(w, 400, "scale_baseline")
		return
	}
	c, err := a.observe(r.Context(), base)
	if err != nil {
		writeError(w, 409, "scale_identity")
		return
	}
	s, err := a.current()
	if err != nil {
		writeError(w, 500, "state_unavailable")
		return
	}
	var cfg *Config
	if id != "" {
		if s == nil || s.ID != id || s.Status != Failed || s.ClusterUID != c.UID || (base.SHA256 != s.BaselineHash && base.SHA256 != s.Config.SHA256) {
			writeError(w, 409, "scale_resume")
			return
		}
		cfg, err = a.request(s)
		if err != nil {
			writeError(w, 409, "scale_resume")
			return
		}
		if !s.locked() {
			s.reset()
		}
		s.Status, s.Error = Running, nil
		s.Resume = ResumeState{}
		err = a.save(s)
	} else {
		if s != nil && s.Status == Failed && s.locked() {
			writeError(w, 409, "scale_locked")
			return
		}
		s = &scaleState{ClusterUID: c.UID, FSID: c.Ceph.FSID, FromDraft: draft, BaselineHash: base.SHA256}
		cfg, err = a.validateAndMerge(base, c, req, s)
		if err != nil {
			writeInvalidConfig(w, err)
			return
		}
		if r.URL.Path == "/api/v1/scale-out/validate" {
			writeJSON(w, 200, s.Diff)
			return
		}
		err = a.create(s, cfg)
	}
	if err != nil {
		writeError(w, 500, "state_unavailable")
		return
	}
	srv := a.server
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.ctx.Err() != nil || srv.cancelInstall != nil {
		s.Interrupt()
		_ = a.save(s)
		writeError(w, 409, "workdir_locked")
		return
	}
	ctx, cancel := context.WithCancel(srv.ctx)
	a.active, a.cancel, a.events = s.ID, cancel, newEventBuffer(1024)
	j := scaleJob{scaleStore: a.scaleStore, state: s, cfg: cfg, events: a.events}
	srv.tasks.Add(1)
	started = true
	go func() {
		defer srv.tasks.Done()
		defer lock.Close()
		defer cancel()
		if err := j.run(ctx, c); err != nil {
			fmt.Fprintf(srv.opts.Output, "扩容 %s 未完成，请查看步骤日志\n", s.ID)
		}
		srv.mu.Lock()
		a.active, a.cancel = "", nil
		srv.mu.Unlock()
	}()
	writeJSON(w, 202, map[string]string{"id": s.ID})
}

func (a *scaleOutController) get(w http.ResponseWriter, r *http.Request) {
	s, err := a.load(r.PathValue("id"))
	if err != nil {
		writeError(w, 404, "run_not_found")
		return
	}
	writeJSON(w, 200, s.snapshot())
}
func (a *scaleOutController) stop(w http.ResponseWriter, r *http.Request) {
	a.server.mu.Lock()
	defer a.server.mu.Unlock()
	if a.active != r.PathValue("id") || a.cancel == nil {
		writeError(w, 409, "scale_inactive")
		return
	}
	a.cancel()
	writeJSON(w, 202, map[string]string{"id": a.active})
}
func (a *scaleOutController) logs(w http.ResponseWriter, r *http.Request) {
	s, err := a.load(r.PathValue("id"))
	if err != nil {
		writeError(w, 404, "run_not_found")
		return
	}
	serveOperationLogs(w, r, &s.RunState, a.path(s.ID, "logs"))
}

func serveOperationLogs(w http.ResponseWriter, r *http.Request, s *RunState, dir string) {
	id := r.PathValue("step")
	stage := s.stepStage(id)
	_, step, err := s.findStep(stage, id)
	if err != nil {
		writeError(w, 400, "invalid_step")
		return
	}
	if step.Status == Pending || step.Skipped {
		writeError(w, 409, "step_not_started")
		return
	}
	var offset int64
	if raw := r.URL.Query().Get("offset"); raw != "" {
		if offset, err = strconv.ParseInt(raw, 10, 64); err != nil || offset < 0 {
			writeError(w, 400, "invalid_offset")
			return
		}
	}
	path := filepath.Join(dir, fmt.Sprintf("stage-%d", stage), id+".log")
	content, next, done, err := readLog(path, offset, step.Status != Running)
	if err != nil {
		writeError(w, 400, "invalid_offset")
		return
	}
	writeJSON(w, 200, map[string]any{"content": content, "nextOffset": next, "done": done})
}

func (a *scaleOutController) stream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := a.load(id); err != nil {
		writeError(w, 404, "run_not_found")
		return
	}
	a.server.mu.Lock()
	b := a.events
	if a.active != id {
		b = nil
	}
	a.server.mu.Unlock()
	serveOperationEvents(w, r, a.server.ctx, b, func() (any, Status, error) {
		s, err := a.load(id)
		if err != nil {
			return nil, "", err
		}
		return s.snapshot(), s.Status, nil
	})
}

func serveOperationEvents(w http.ResponseWriter, r *http.Request, ctx context.Context, b *eventBuffer, load func() (any, Status, error)) {
	f, ok := w.(http.Flusher)
	if !ok {
		writeError(w, 500, "stream_unavailable")
		return
	}
	var last uint64
	if raw := r.Header.Get("Last-Event-ID"); raw != "" {
		var err error
		if last, err = strconv.ParseUint(raw, 10, 64); err != nil || last >= 1<<63 {
			writeError(w, 400, "invalid_event_id")
			return
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	send := func(n uint64, kind string, raw []byte) bool {
		if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", n, kind, raw); err != nil {
			return false
		}
		last = n
		f.Flush()
		return true
	}
	snapshot := func(n uint64) bool {
		data, status, err := load()
		if err != nil {
			return false
		}
		raw, _ := json.Marshal(data)
		return send(n, "snapshot", raw) && status == Running
	}
	if b == nil {
		snapshot(last + 1)
		return
	}
	if last == 0 && !snapshot(b.nextID(0)) {
		return
	}
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		events, wake, stale := b.since(last)
		if stale {
			if !snapshot(b.nextID(last)) {
				return
			}
			continue
		}
		for _, event := range events {
			if !send(event.ID, event.Type, event.Data) {
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-r.Context().Done():
			return
		case <-wake:
		case <-tick.C:
			if n, ok := b.idleID(last); ok && !send(n, "heartbeat", []byte("{}")) {
				return
			}
		}
	}
}
