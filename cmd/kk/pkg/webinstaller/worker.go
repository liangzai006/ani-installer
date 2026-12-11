package webinstaller

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync"
)

// WorkerRequest is sent over the worker's private stdin; it can contain credentials.
type WorkerRequest struct {
	ClusterYAML        string           `json:"clusterYAML"`
	Artifact           string           `json:"artifact"`
	WorkDir            string           `json:"workDir"`
	LogDir             string           `json:"logDir"`
	StorageMode        string           `json:"storageMode"`
	Ports              map[string][]int `json:"ports"`
	InitializeRegistry bool             `json:"initializeRegistry"`
	Resume             bool             `json:"resume,omitempty"`
}
type WorkerMessage struct {
	Event   *Event      `json:"event,omitempty"`
	Finding *Finding    `json:"finding,omitempty"`
	Result  *StepResult `json:"result,omitempty"`
	Error   string      `json:"error,omitempty"`
}
type RuntimeFactory func(context.Context, *Config, WorkerRequest) (Runtimes, error)

// ServeWorker defines a private JSON-lines worker protocol. It calls modules directly.
func ServeWorker(ctx context.Context, in io.Reader, out io.Writer, factory RuntimeFactory) error {
	var req WorkerRequest
	if err := json.NewDecoder(in).Decode(&req); err != nil {
		return fmt.Errorf("invalid worker request")
	}
	lock, err := AcquireWorkLock(req.WorkDir)
	if err != nil {
		return err
	}
	defer lock.Close()
	store, err := OpenStore(req.WorkDir)
	if err != nil {
		return fmt.Errorf("state unavailable")
	}
	previous, err := store.Snapshot()
	if err != nil {
		return fmt.Errorf("state unavailable")
	}
	enc := json.NewEncoder(out)
	var mu sync.Mutex
	send := func(m WorkerMessage) { mu.Lock(); defer mu.Unlock(); _ = enc.Encode(m) }
	event := func(e Event) { send(WorkerMessage{Event: &e}) }
	fail := func(stage int, code string) error {
		event(Event{Stage: stage, Status: "Failed"})
		send(WorkerMessage{Error: code})
		return fmt.Errorf("%s", code)
	}
	event(Event{Stage: 1, Status: "Running"})
	cfg, err := ParseConfig([]byte(req.ClusterYAML))
	if err != nil {
		return fail(1, "configuration_invalid")
	}
	event(Event{Stage: 1, Status: "Succeeded"})
	if previous != nil {
		if err = CheckConfigLock(previous.Config, cfg, req.Artifact, req.StorageMode); err != nil {
			return err
		}
		if !req.Resume {
			return fmt.Errorf("run already exists")
		}
	} else if req.Resume {
		return fmt.Errorf("no run to resume")
	}
	if previous == nil {
		event(Event{Stage: 2, Status: "Running"})
		findings := Preflight(ctx, &cfg.Cluster, PreflightOptions{Artifact: req.Artifact, StorageMode: req.StorageMode, Ports: req.Ports, InitializeRegistry: req.InitializeRegistry}, nil)
		blocked := false
		redact := newRedactor(cfg)
		for _, f := range findings {
			f := f
			f.Evidence = redact.line(f.Evidence)
			send(WorkerMessage{Finding: &f})
			if f.Severity == "Error" {
				blocked = true
			}
		}
		if blocked {
			return fail(2, "preflight_failed")
		}
		configLock, err := MakeConfigLock(cfg, req.Artifact, req.StorageMode)
		if err != nil {
			return fail(2, "artifact_unavailable")
		}
		state := NewRunState(configLock)
		for _, stage := range []int{1, 2} {
			if err = state.BeginStage(stage); err != nil {
				return err
			}
			if err = state.EndStage(stage, false); err != nil {
				return err
			}
		}
		if err = store.Create(state); err != nil {
			return fmt.Errorf("state unavailable")
		}
		event(Event{Stage: 2, Status: "Succeeded"})
	}
	runtimes, err := factory(ctx, cfg, req)
	if err != nil {
		if previous == nil {
			_ = store.Update(func(s *RunState) error {
				if err := s.BeginStage(3); err != nil {
					return err
				}
				return s.EndStage(3, true)
			})
		}
		return fmt.Errorf("runtime unavailable")
	}
	executor, err := NewExecutor(runtimes, ExecutorOptions{Artifact: req.Artifact, WorkDir: req.WorkDir, LogDir: req.LogDir, StorageMode: req.StorageMode, InitializeRegistry: req.InitializeRegistry, OnEvent: event, Store: store})
	if err != nil {
		if previous == nil {
			_ = store.Update(func(s *RunState) error {
				if err := s.BeginStage(3); err != nil {
					return err
				}
				return s.EndStage(3, true)
			})
		}
		return fmt.Errorf("executor unavailable")
	}
	start := 3
	if previous != nil {
		obs, err := ObserveRuntimeCluster(ctx, runtimes.Cluster)
		if err != nil {
			return fmt.Errorf("%w: cluster state unknown", ErrResumeBlocked)
		}
		verified := map[string]bool{}
		for _, id := range []string{"D01", "R01", "P01", "C01", "C02", "C03", "C05", "C06", "C08", "C16", "C17", "C61", "C62"} {
			verified[id] = true
		}
		if obs.Exists && obs.UID != "" && obs.UID == previous.Config.ClusterUID {
			verified["C26"] = true
		}
		// A partial etcd installation needs its own verification before C17 can be replayed.
		for _, stage := range previous.Stages {
			for _, step := range stage.Steps {
				if step.Status != Pending && (step.ID == "C18" || step.ID == "C19" || step.ID == "C20" || step.ID == "C21") {
					delete(verified, "C17")
				}
			}
		}
		plan, err := PlanResume(previous, cfg, req.Artifact, req.StorageMode, ResumeEvidence{Cluster: obs, VerifiedBoundaries: verified})
		if err != nil {
			return err
		}
		if err = RestoreExecutor(ctx, executor, previous, plan, obs); err != nil {
			return err
		}
		start = plan.Stage
	}
	for stage := start; stage <= 8; stage++ {
		event(Event{Stage: stage, Status: "Running"})
		results, err := executor.RunStage(stage)
		for _, result := range results {
			result := result
			send(WorkerMessage{Result: &result})
		}
		if err != nil {
			return fail(stage, "stage_failed")
		}
		event(Event{Stage: stage, Status: "Succeeded"})
	}
	return nil
}
