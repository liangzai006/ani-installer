package webinstaller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
)

func (s *Server) startRun(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if s.cancelInstall != nil || s.ctx.Err() != nil {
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
	lock, err := AcquireWorkLock(s.opts.WorkDir)
	if err != nil {
		s.mu.Unlock()
		writeError(w, 409, "workdir_locked")
		return
	}
	defer func() {
		if lock != nil {
			lock.Close()
		}
	}()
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
	s.events.reset()
	s.redact = newRedactor(cfg)
	req := installRequest{RunID: id, ClusterYAML: d.YAML, Artifact: d.Artifact, WorkDir: s.opts.WorkDir, LogDir: filepath.Join(s.opts.WorkDir, ".ani-web", "logs"), StorageMode: d.StorageMode, Ports: d.Ports, InitializeRegistry: d.InitializeRegistry}
	ch, err := s.startInstallation(req, lock)
	if err == nil {
		lock = nil
	}
	s.mu.Unlock()
	if err != nil {
		writeError(w, 500, "worker_unavailable")
		return
	}
	s.waitAccepted(w, r, id, ch)
}
func (s *Server) resumeRun(w http.ResponseWriter, r *http.Request) { s.resume(w, r, "") }
func (s *Server) retryStep(w http.ResponseWriter, r *http.Request) {
	s.resume(w, r, r.PathValue("step"))
}
func (s *Server) resume(w http.ResponseWriter, r *http.Request, stepID string) {
	id := r.PathValue("id")
	s.mu.Lock()
	if id == "" || s.runID != id {
		s.mu.Unlock()
		writeError(w, 404, "run_not_found")
		return
	}
	if s.cancelInstall != nil || s.ctx.Err() != nil {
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
	defer func() {
		if lock != nil {
			lock.Close()
		}
	}()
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
		stage := state.stepStage(stepID)
		if stage == 0 {
			s.mu.Unlock()
			writeError(w, 400, "invalid_step")
			return
		}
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
	if !state.checksFailed() {
		if err = CheckConfigLock(state.Config, cfg, d.Artifact, d.StorageMode); err != nil {
			s.mu.Unlock()
			writeError(w, 409, "topology_locked")
			return
		}
	}
	s.redact = newRedactor(cfg)
	req := installRequest{RunID: id, ClusterYAML: d.YAML, Artifact: d.Artifact, WorkDir: s.opts.WorkDir, LogDir: filepath.Join(s.opts.WorkDir, ".ani-web", "logs"), StorageMode: d.StorageMode, Ports: d.Ports, InitializeRegistry: d.InitializeRegistry, Resume: true, RetryStep: stepID}
	ch, err := s.startInstallation(req, lock)
	if err == nil {
		lock = nil
	}
	s.mu.Unlock()
	if err != nil {
		writeError(w, 500, "worker_unavailable")
		return
	}
	s.waitAccepted(w, r, id, ch)
}
func (s *Server) stepPath(stage int, id string) string {
	return filepath.Join(s.opts.WorkDir, ".ani-web", "logs", fmt.Sprintf("stage-%d", stage), id+".log")
}

type runMarker struct {
	ID string `json:"id"`
}

// Called with s.mu held. Once started, the installation owns the work lock.
func (s *Server) startInstallation(req installRequest, lock *WorkLock) (<-chan string, error) {
	marker, err := json.Marshal(runMarker{ID: req.RunID})
	if err != nil {
		return nil, err
	}
	if err := atomicPrivateFile(filepath.Join(s.opts.WorkDir, ".ani-web", "run.json"), marker); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.runID, s.cancelInstall, s.stopping = req.RunID, cancel, false
	accepted := make(chan string, 1)

	s.tasks.Add(1)
	go func() {
		defer s.tasks.Done()
		defer cancel()
		err := s.install(ctx, req, func(m installUpdate) {
			if m.Accepted {
				accepted <- "accepted"
			}
			s.onInstallUpdate(m)
		})
		s.mu.Lock()
		defer s.mu.Unlock()
		s.reconcileRun(req.RunID)
		lock.Close()
		s.cancelInstall, s.stopping = nil, false
		s.events.publish("snapshot", map[string]string{"id": req.RunID})
		if err != nil {
			code := "worker_failed"
			switch {
			case errors.Is(err, context.Canceled):
				code = "interrupted"
			case errors.Is(err, ErrResumeBlocked):
				code = "resume_blocked"
			case errors.Is(err, ErrTopologyChanged):
				code = "topology_changed"
			case errors.Is(err, ErrArtifactUnavailable):
				code = "artifact_unavailable"
			default:
				switch err.Error() {
				case "stage_failed", "configuration_invalid", "artifact_unavailable":
					code = err.Error()
				}
			}
			fmt.Fprintln(s.opts.Output, "安装结束", code)
			s.events.publish("error", map[string]string{"error": code})
			select {
			case accepted <- code:
			default:
			}
		}
	}()
	return accepted, nil
}

func (s *Server) installationStatus() (active, stopping bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cancelInstall != nil, s.stopping
}

func (s *Server) Close() {
	s.mu.Lock()
	s.cancel()
	if s.cancelInstall != nil {
		fmt.Fprintln(s.opts.Output, "正在停止安装，等待当前模块结束…")
	}
	s.mu.Unlock()
	s.tasks.Wait()
}
