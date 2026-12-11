package webinstaller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
)

func (s *Server) startRun(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PreflightID string `json:"preflightID"`
	}
	if decodeJSON(r, &body) != nil || body.PreflightID == "" {
		writeError(w, 400, "preflight_required")
		return
	}
	s.mu.Lock()
	if active, _ := s.worker.active(); active || s.preflightRunning {
		s.mu.Unlock()
		writeError(w, 409, "workdir_locked")
		return
	}
	d, err := s.draft()
	if err != nil {
		s.mu.Unlock()
		writeError(w, 500, "config_unavailable")
		return
	}
	cfg, err := validDraft(d, true)
	if err != nil {
		s.mu.Unlock()
		writeError(w, 400, "invalid_config")
		return
	}
	current, err := MakeConfigLock(cfg, d.Artifact, d.StorageMode)
	if err != nil {
		s.mu.Unlock()
		writeError(w, 400, "artifact_unavailable")
		return
	}
	report, ok := s.reports[body.PreflightID]
	if !ok || report.Status != "Succeeded" || !report.Passed || report.ConfigSHA != current.SHA256 || report.TopologySHA != current.TopologySHA256 || report.DraftSHA != draftHash(d) {
		s.mu.Unlock()
		writeError(w, 409, "preflight_stale_or_failed")
		return
	}
	lock, err := AcquireWorkLock(s.opts.WorkDir)
	if err != nil {
		s.mu.Unlock()
		writeError(w, 409, "workdir_locked")
		return
	}
	defer lock.Close()
	store, err := OpenStore(s.opts.WorkDir)
	if err != nil {
		s.mu.Unlock()
		writeError(w, 500, "state_unavailable")
		return
	}
	state, err := store.Snapshot()
	if err != nil {
		s.mu.Unlock()
		writeError(w, 500, "state_unavailable")
		return
	}
	if state != nil {
		s.mu.Unlock()
		writeError(w, 409, "run_exists")
		return
	}
	id, err := newID()
	if err != nil {
		s.mu.Unlock()
		writeError(w, 500, "worker_unavailable")
		return
	}
	marker, _ := json.Marshal(map[string]string{"id": id})
	if err = atomicPrivateFile(filepath.Join(s.opts.WorkDir, ".kk-web", "run.json"), marker); err != nil {
		s.mu.Unlock()
		writeError(w, 500, "state_unavailable")
		return
	}
	s.runID = id
	s.events.reset()
	s.redact = newRedactor(cfg)
	req := WorkerRequest{RunID: id, ClusterYAML: d.YAML, Artifact: d.Artifact, WorkDir: s.opts.WorkDir, LogDir: filepath.Join(s.opts.WorkDir, ".kk-web", "logs"), StorageMode: d.StorageMode, Ports: d.Ports, InitializeRegistry: d.InitializeRegistry, ApprovedConfigSHA: current.SHA256, ApprovedTopologySHA: current.TopologySHA256}
	ch, err := s.worker.start(req, lock)
	s.mu.Unlock()
	if err != nil {
		if err == ErrWorkerActive {
			writeError(w, 409, "workdir_locked")
		} else {
			writeError(w, 500, "worker_unavailable")
		}
		return
	}
	s.waitAccepted(w, r, id, ch)
}
func (s *Server) resumeRun(w http.ResponseWriter, r *http.Request) { s.resume(w, r, "") }
func (s *Server) retryStep(w http.ResponseWriter, r *http.Request) {
	step := r.PathValue("step")
	if _, ok := s.stepPath(step); !ok {
		writeError(w, 400, "invalid_step")
		return
	}
	s.resume(w, r, step)
}
func (s *Server) resume(w http.ResponseWriter, r *http.Request, stepID string) {
	id := r.PathValue("id")
	s.mu.Lock()
	if id == "" || s.runID != id {
		s.mu.Unlock()
		writeError(w, 404, "run_not_found")
		return
	}
	if active, _ := s.worker.active(); active || s.preflightRunning {
		s.mu.Unlock()
		writeError(w, 409, "workdir_locked")
		return
	}
	lock, err := AcquireWorkLock(s.opts.WorkDir)
	if err != nil {
		s.mu.Unlock()
		writeError(w, 409, "workdir_locked")
		return
	}
	defer lock.Close()
	store, err := OpenStore(s.opts.WorkDir)
	if err != nil {
		s.mu.Unlock()
		writeError(w, 500, "state_unavailable")
		return
	}
	state, err := store.Snapshot()
	if err != nil || state == nil {
		s.mu.Unlock()
		writeError(w, 404, "run_not_found")
		return
	}
	if state.Status != Failed {
		s.mu.Unlock()
		writeError(w, 409, "run_not_resumable")
		return
	}
	if stepID != "" {
		stage := stepStage(stepID)
		snapshot := *state
		snapshot.Resume.RequiresReconcile = false
		if err := CanRetryStep(&snapshot, stage, stepID); err != nil {
			s.mu.Unlock()
			writeError(w, 409, "step_not_retryable")
			return
		}
	}
	d, err := s.draft()
	if err != nil {
		s.mu.Unlock()
		writeError(w, 500, "config_unavailable")
		return
	}
	cfg, err := validDraft(d, true)
	if err != nil {
		s.mu.Unlock()
		writeError(w, 400, "invalid_config")
		return
	}
	if err = CheckConfigLock(state.Config, cfg, d.Artifact, d.StorageMode); err != nil {
		s.mu.Unlock()
		writeError(w, 409, "topology_locked")
		return
	}
	s.redact = newRedactor(cfg)
	req := WorkerRequest{RunID: id, ClusterYAML: d.YAML, Artifact: d.Artifact, WorkDir: s.opts.WorkDir, LogDir: filepath.Join(s.opts.WorkDir, ".kk-web", "logs"), StorageMode: d.StorageMode, Ports: d.Ports, InitializeRegistry: d.InitializeRegistry, Resume: true, RetryStep: stepID}
	ch, err := s.worker.start(req, lock)
	s.mu.Unlock()
	if err != nil {
		if err == ErrWorkerActive {
			writeError(w, 409, "workdir_locked")
		} else {
			writeError(w, 500, "worker_unavailable")
		}
		return
	}
	s.waitAccepted(w, r, id, ch)
}
func stepStage(id string) int {
	var n int
	if len(id) != 3 {
		return 0
	}
	if _, err := fmt.Sscanf(id[1:], "%02d", &n); err != nil {
		return 0
	}
	if id != fmt.Sprintf("%c%02d", id[0], n) {
		return 0
	}
	switch id[0] {
	case 'D':
		if n >= 1 && n <= 6 {
			return 3
		}
	case 'R':
		if n >= 1 && n <= 7 {
			return 4
		}
	case 'P':
		if n >= 1 && n <= 3 {
			return 4
		}
	case 'C':
		switch {
		case n >= 1 && n <= 29:
			return 5
		case n >= 30 && n <= 35:
			return 6
		case n >= 36 && n <= 69:
			return 7
		case n >= 70 && n <= 80:
			return 8
		}
	}
	return 0
}
func (s *Server) stepPath(id string) (string, bool) {
	stage := stepStage(id)
	if stage == 0 {
		return "", false
	}
	return filepath.Join(s.opts.WorkDir, ".kk-web", "logs", fmt.Sprintf("stage-%d", stage), id+".log"), true
}
