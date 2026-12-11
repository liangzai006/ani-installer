package webinstaller

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/sys/unix"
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
		return err
	}
	lock, err := os.OpenFile(filepath.Join(os.TempDir(), "kk-webinstaller.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return fmt.Errorf("another installer is running: %w", err)
	}
	defer unix.Flock(int(lock.Fd()), unix.LOCK_UN)
	enc := json.NewEncoder(out)
	var mu sync.Mutex
	send := func(m WorkerMessage) { mu.Lock(); defer mu.Unlock(); _ = enc.Encode(m) }
	event := func(e Event) { send(WorkerMessage{Event: &e}) }
	fail := func(stage int, err error) error {
		event(Event{Stage: stage, Status: "Failed"})
		send(WorkerMessage{Error: err.Error()})
		return err
	}
	event(Event{Stage: 1, Status: "Running"})
	cfg, err := ParseConfig([]byte(req.ClusterYAML))
	if err != nil {
		return fail(1, err)
	}
	event(Event{Stage: 1, Status: "Succeeded"})
	event(Event{Stage: 2, Status: "Running"})
	findings := Preflight(ctx, &cfg.Cluster, PreflightOptions{Artifact: req.Artifact, StorageMode: req.StorageMode, Ports: req.Ports, InitializeRegistry: req.InitializeRegistry}, nil)
	blocked := false
	for _, f := range findings {
		f := f
		send(WorkerMessage{Finding: &f})
		if f.Severity == "Error" {
			blocked = true
		}
	}
	if blocked {
		return fail(2, fmt.Errorf("preflight failed"))
	}
	event(Event{Stage: 2, Status: "Succeeded"})
	runtimes, err := factory(ctx, cfg, req)
	if err != nil {
		return err
	}
	executor, err := NewExecutor(runtimes, ExecutorOptions{Artifact: req.Artifact, WorkDir: req.WorkDir, LogDir: req.LogDir, StorageMode: req.StorageMode, InitializeRegistry: req.InitializeRegistry, OnEvent: event})
	if err != nil {
		return err
	}
	for stage := 3; stage <= 8; stage++ {
		event(Event{Stage: stage, Status: "Running"})
		results, err := executor.RunStage(stage)
		for _, result := range results {
			result := result
			send(WorkerMessage{Result: &result})
		}
		if err != nil {
			return fail(stage, err)
		}
		event(Event{Stage: stage, Status: "Succeeded"})
	}
	return nil
}
