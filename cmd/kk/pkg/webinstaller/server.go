package webinstaller

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/config/templates"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/version/kubernetes"
	"gopkg.in/yaml.v3"
)

type ServerOptions struct {
	WorkDir         string
	WorkerPath      string
	WorkerArguments []string
	Preflight       func(*Config, PreflightOptions) []Finding
}
type preflightReport struct {
	ID          string    `json:"id"`
	Status      string    `json:"status"`
	Findings    []Finding `json:"findings"`
	ConfigSHA   string    `json:"-"`
	TopologySHA string    `json:"-"`
	DraftSHA    string    `json:"-"`
	Passed      bool      `json:"passed"`
}
type Server struct {
	opts             ServerOptions
	mu               sync.Mutex
	reports          map[string]*preflightReport
	preflightRunning bool
	runID            string
	events           *eventBuffer
	worker           *workerProcess
	redact           *redactor
}

func NewServer(opts ServerOptions) (*Server, error) {
	work, err := filepath.Abs(opts.WorkDir)
	if err != nil {
		return nil, fmt.Errorf("invalid_workdir")
	}
	opts.WorkDir = work
	if filepath.Base(work) != "kubekey" {
		return nil, fmt.Errorf("workdir_must_be_kubekey")
	}
	if opts.WorkerPath == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, fmt.Errorf("worker_unavailable")
		}
		opts.WorkerPath = filepath.Join(filepath.Dir(exe), "kk-web-worker")
	}
	if opts.Preflight == nil {
		opts.Preflight = func(c *Config, o PreflightOptions) []Finding {
			return Preflight(context.Background(), &c.Cluster, o, nil)
		}
	}
	s := &Server{opts: opts, reports: map[string]*preflightReport{}, events: newEventBuffer(1024)}
	s.worker = &workerProcess{workDir: work, executable: opts.WorkerPath, arguments: opts.WorkerArguments, onMessage: s.onWorkerMessage}
	var marker workerIdentity
	if b, err := os.ReadFile(filepath.Join(work, ".kk-web", "run.json")); err == nil && json.Unmarshal(b, &marker) == nil {
		s.runID = marker.ID
		if s.worker.matches(&marker) {
			s.worker.reconnect(marker)
			s.watchRecoveredWorker(marker.ID)
		} else if lock, err := AcquireWorkLock(work); err == nil {
			_, _ = OpenStore(work)
			_ = lock.Close()
		}
	}
	return s, nil
}
func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
func defaultDraft() (Draft, error) {
	raw, err := templates.GenerateCluster(&templates.Options{Name: "ani", KubeVersion: api.DefaultKubeVersion, ContainerManager: "containerd"})
	if err != nil {
		return Draft{}, err
	}
	var doc yaml.Node
	if err = yaml.Unmarshal([]byte(raw), &doc); err != nil {
		return Draft{}, err
	}
	field := func(n *yaml.Node, key string) *yaml.Node {
		if n == nil {
			return nil
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == key {
				return n.Content[i+1]
			}
		}
		return nil
	}
	spec := field(doc.Content[0], "spec")
	if n := field(spec, "hosts"); n != nil {
		_ = n.Encode([]any{})
	}
	if n := field(spec, "roleGroups"); n != nil {
		_ = n.Encode(map[string][]string{"etcd": {}, "control-plane": {}, "worker": {}, "registry": {}})
	}
	if n := field(field(field(spec, "storage"), "ceph"), "nodes"); n != nil {
		_ = n.Encode([]any{})
	}
	if n := field(field(spec, "dns"), "dnsEtcHosts"); n != nil {
		_ = n.Encode("")
	}
	if n := field(field(field(spec, "network"), "kcn"), "managementInterface"); n != nil {
		_ = n.Encode("")
	}
	var out bytes.Buffer
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err = encoder.Encode(&doc); err != nil {
		return Draft{}, err
	}
	if err = encoder.Close(); err != nil {
		return Draft{}, err
	}
	return Draft{YAML: out.String(), StorageMode: "ceph", InitializeRegistry: true}, nil
}
func (s *Server) draft() (Draft, error) {
	d, err := readDraft(s.opts.WorkDir)
	if os.IsNotExist(err) {
		return defaultDraft()
	}
	return d, err
}
func (s *Server) hasRun(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return id != "" && s.runID == id
}
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/bootstrap", s.bootstrap)
	mux.HandleFunc("GET /api/v1/config", s.getConfig)
	mux.HandleFunc("PUT /api/v1/config", s.putConfig)
	mux.HandleFunc("POST /api/v1/config/validate", s.validateConfig)
	mux.HandleFunc("POST /api/v1/preflight", s.startPreflight)
	mux.HandleFunc("GET /api/v1/preflight/{id}", s.getPreflight)
	mux.HandleFunc("POST /api/v1/runs", s.startRun)
	mux.HandleFunc("GET /api/v1/runs/{id}", s.getRun)
	mux.HandleFunc("POST /api/v1/runs/{id}/resume", s.resumeRun)
	mux.HandleFunc("POST /api/v1/runs/{id}/steps/{step}/retry", s.retryStep)
	mux.HandleFunc("POST /api/v1/runs/{id}/stop", s.stopRun)
	mux.HandleFunc("GET /api/v1/runs/{id}/steps/{step}/logs", s.getLogs)
	mux.HandleFunc("GET /api/v1/runs/{id}/events", func(w http.ResponseWriter, r *http.Request) { s.serveEvents(w, r, r.PathValue("id")) })
	return mux
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}
func decodeJSON(r *http.Request, v any) error {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20)).Decode(v)
}
func (s *Server) bootstrap(w http.ResponseWriter, r *http.Request) {
	d, err := defaultDraft()
	if err != nil {
		writeError(w, 500, "bootstrap_unavailable")
		return
	}
	yaml, err := scrubYAML(d.YAML)
	if err != nil {
		writeError(w, 500, "bootstrap_unavailable")
		return
	}
	writeJSON(w, 200, map[string]any{"yaml": yaml, "versions": kubernetes.SupportedK8sVersionList(), "workDir": s.opts.WorkDir, "offline": true, "storageMode": "ceph", "initializeRegistry": true})
}
func (s *Server) snapshotEvent(id string) any {
	state, _ := ReadState(s.opts.WorkDir)
	state = s.safeState(state)
	offsets := map[string]int64{}
	if state != nil {
		for _, stage := range state.Stages {
			for _, step := range stage.Steps {
				path, ok := s.stepPath(step.ID)
				if ok {
					if st, err := os.Stat(path); err == nil {
						offsets[step.ID] = st.Size()
					}
				}
			}
		}
	}
	return map[string]any{"id": id, "state": state, "logOffsets": offsets}
}
func (s *Server) onWorkerMessage(m WorkerMessage) {
	if m.Heartbeat {
		s.events.publish("heartbeat", map[string]any{"time": time.Now().UTC()})
		return
	}
	if m.Event != nil {
		e := *m.Event
		s.mu.Lock()
		redact := s.redact
		s.mu.Unlock()
		if e.Step != "" {
			if redact != nil {
				e.Step = redact.line(e.Step)
			} else {
				e.Step = "[REDACTED]"
			}
		}
		switch e.Status {
		case "", "Pending", "Running", "Succeeded", "Failed":
		default:
			e.Status = ""
		}
		if e.Line != "" {
			if redact != nil {
				e.Line = redact.line(e.Line)
			} else {
				e.Line = "[REDACTED]"
			}
			s.events.publish("log", e)
		} else if e.Step != "" {
			kind := "module.finished"
			if e.Status == "Running" {
				kind = "module.started"
			}
			s.events.publish(kind, e)
		} else {
			s.events.publish("snapshot", s.snapshotEvent(s.currentRunID()))
		}
	}
	if m.Result != nil {
		for node, status := range m.Result.Nodes {
			step := m.Result.ID
			s.mu.Lock()
			redact := s.redact
			s.mu.Unlock()
			if redact != nil {
				step = redact.line(step)
				node = redact.line(node)
				status = redact.line(status)
			} else {
				step = "[REDACTED]"
				node = "[REDACTED]"
				status = "[REDACTED]"
			}
			s.events.publish("node.result", map[string]string{"step": step, "node": node, "status": status})
		}
	}
	if m.Error != "" {
		s.events.publish("error", map[string]string{"error": safeWorkerError(m.Error)})
	}
}
func (s *Server) currentRunID() string { s.mu.Lock(); defer s.mu.Unlock(); return s.runID }
func safeWorkerError(code string) string {
	switch code {
	case "workdir_locked", "topology_changed", "artifact_unavailable", "resume_blocked", "stage_failed", "preflight_failed", "configuration_invalid", "interrupted":
		return code
	}
	return "worker_failed"
}

// A reattached server cannot inherit the original event pipe. Rebuild notifications
// from the worker's persisted state and step logs while that process is alive.
func (s *Server) watchRecoveredWorker(id string) {
	go func() {
		offsets := map[string]int64{}
		var lastState []byte
		for {
			state, _ := ReadState(s.opts.WorkDir)
			if state != nil {
				raw, _ := json.Marshal(state)
				if !bytes.Equal(raw, lastState) {
					s.events.publish("snapshot", s.snapshotEvent(id))
					lastState = raw
				}
				s.mu.Lock()
				draft, err := s.draft()
				s.mu.Unlock()
				if err == nil {
					cfg, err := ParseConfig([]byte(draft.YAML))
					if err == nil {
						for _, stage := range state.Stages {
							for _, step := range stage.Steps {
								path, ok := s.stepPath(step.ID)
								if !ok {
									continue
								}
								text, next, _, err := readLog(path, offsets[step.ID], step.Status == Succeeded || step.Status == Failed, newRedactor(cfg))
								if err == nil {
									offsets[step.ID] = next
									if text != "" {
										s.events.publish("log", Event{Stage: stage.Number, Step: step.ID, Line: text})
									}
								}
							}
						}
					}
				}
			}
			active, _ := s.worker.active()
			if !active {
				return
			}
			time.Sleep(time.Second)
		}
	}()
}
