package webinstaller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/logger"
)

type installRequest struct {
	ClusterYAML, RunID, Artifact, WorkDir, LogDir, StorageMode string
	Ports                                                      map[string][]int
	InitializeRegistry, Resume                                 bool
	RetryStep                                                  string
}
type installUpdate struct {
	Event    *Event
	Result   *StepResult
	Accepted bool
}

func runInstallation(ctx context.Context, req installRequest, send func(installUpdate)) error {
	store, err := OpenStore(req.WorkDir)
	if err != nil {
		return fmt.Errorf("state unavailable")
	}
	previous, err := store.Snapshot()
	if err != nil {
		return fmt.Errorf("state unavailable")
	}
	event := func(e Event) { send(installUpdate{Event: &e}) }
	fail := func(stage int, code string) error {
		event(Event{Stage: stage, Status: "Failed"})
		return errors.New(code)
	}
	cfg, err := ParseConfig([]byte(req.ClusterYAML))
	if err != nil {
		return fail(1, "configuration_invalid")
	}
	checks := previous == nil || previous.checksFailed()
	if (previous != nil) != req.Resume {
		return fmt.Errorf("run state does not match request")
	}
	if checks {
		lock, err := MakeConfigLock(cfg, req.Artifact, req.StorageMode)
		if err != nil {
			return err
		}
		// A changed inventory starts fresh. Otherwise keep completed checks.
		state := previous
		if state == nil || state.Config != lock || state.stepStage("S02") != 2 {
			state = NewRunState(lock)
			// KK defaults to Docker when the imported YAML omits containerManager.
			if manager := cfg.Cluster.Spec.Kubernetes.ContainerManager; manager != "" && manager != api.Docker {
				core := &state.Stages[4]
				core.Steps = slices.DeleteFunc(core.Steps, func(step StepState) bool { return step.ID == "C14" })
			}
		}
		state.Resume.RequiresReconcile = false
		state.Error = nil
		state.Status = Running
		if previous == nil {
			err = store.Create(state)
		} else {
			err = store.Update(func(s *RunState) error { *s = *state; return nil })
		}
		if err != nil {
			return err
		}
		send(installUpdate{Accepted: true})
		if err := runInitialChecks(ctx, store, cfg, req, nil, event); err != nil {
			return err
		}
	} else if err := CheckConfigLock(previous.Config, cfg, req.Artifact, req.StorageMode); err != nil {
		return err
	}
	previousLogger := logger.Log
	defer func() { logger.Log = previousLogger }()
	runtimes, err := nativeRuntimes(cfg, req)
	if err != nil {
		if checks {
			_ = store.Update(func(s *RunState) error { return s.EndStage(2, true) })
		}
		return fmt.Errorf("runtime unavailable")
	}
	// A failed or stopped installation can leave native SSH connections open.
	for _, rt := range []*common.KubeRuntime{runtimes.Dependencies, runtimes.Registry, runtimes.Images, runtimes.Cluster} {
		for _, host := range rt.GetAllHosts() {
			defer rt.GetConnector().Close(host)
		}
	}
	executor, err := NewExecutor(runtimes, ExecutorOptions{Artifact: req.Artifact, WorkDir: req.WorkDir, LogDir: req.LogDir, StorageMode: req.StorageMode, InitializeRegistry: req.InitializeRegistry, OnEvent: event, Store: store})
	if err != nil {
		if checks {
			_ = store.Update(func(s *RunState) error { return s.EndStage(2, true) })
		}
		return fmt.Errorf("executor unavailable: %w", err)
	}
	start := 2
	if !checks {
		obs, err := ObserveRuntimeCluster(ctx, runtimes.Cluster)
		if err != nil {
			return fmt.Errorf("%w: cluster state unknown", ErrResumeBlocked)
		}
		plan, err := PlanResume(previous, cfg, req.Artifact, req.StorageMode, obs)
		if err != nil {
			return err
		}
		if req.RetryStep != "" && plan.StepID != req.RetryStep {
			return fmt.Errorf("%w: retry boundary changed", ErrResumeBlocked)
		}
		if err = RestoreExecutor(ctx, executor, previous, plan, obs); err != nil {
			return err
		}
		start = plan.Stage
		send(installUpdate{Accepted: true})
	}
	for stage := start; stage <= 8; stage++ {
		if ctx.Err() != nil {
			_ = store.Update(func(s *RunState) error { s.Interrupt(); return nil })
			return ctx.Err()
		}
		event(Event{Stage: stage, Status: "Running"})
		results, err := executor.RunStage(ctx, stage)
		for _, result := range results {
			result := result
			send(installUpdate{Result: &result})
		}
		if err != nil {
			if errors.Is(err, context.Canceled) {
				_ = store.Update(func(s *RunState) error { s.Interrupt(); return nil })
				return err
			}
			return fail(stage, "stage_failed")
		}
		event(Event{Stage: stage, Status: "Succeeded"})
	}
	return nil
}

func runInitialChecks(ctx context.Context, store *Store, cfg *Config, req installRequest, probe Probe, event func(Event)) error {
	spec := cfg.Cluster.Spec
	hosts := api.SetDefaultHostsCfg(&spec)
	state, err := store.Snapshot()
	if err != nil {
		return err
	}
	for stage, title := range []string{"测试节点连通性", "检查环境与配置"} {
		stage++
		if state.Stages[stage-1].Status == Succeeded {
			continue
		}
		id := fmt.Sprintf("S%02d", stage)
		_, step, err := state.findStep(stage, id)
		if err != nil {
			return err
		}
		if step.Status == Succeeded {
			// S02 passed before a native Ceph or network check failed.
			return store.Update(func(s *RunState) error { return s.BeginStage(stage) })
		}
		if err := store.Update(func(s *RunState) error {
			if err := s.BeginStage(stage); err != nil {
				return err
			}
			return s.BeginStep(stage, id)
		}); err != nil {
			return err
		}
		event(Event{Stage: stage, Step: id, Status: "Running"})
		f, err := openStepLog(req.LogDir, stage, id)
		if err != nil {
			if saveErr := store.Update(func(s *RunState) error { return s.EndStep(stage, id, false, "", nil, true) }); saveErr != nil {
				return saveErr
			}
			return err
		}
		write := func(line string) {
			fmt.Fprintln(f, line)
			event(Event{Stage: stage, Step: id, Line: line})
		}
		write(title)
		failed := false
		nodes := map[string]string{}
		add := func(node, check, severity, evidence, remedy string) {
			if severity == "Error" {
				failed = true
				if node != "" {
					nodes[node] = "failed"
				}
			}
			write(strings.TrimSpace(strings.Join([]string{node, check, severity, evidence, remedy}, " ")))
		}
		if stage == 2 {
			if err := checkInstallSettings(&spec); err != nil {
				add("", "配置", "Error", err.Error(), "")
			}
		}
		for _, host := range hosts {
			if ctx.Err() != nil {
				break
			}
			write("正在检查 " + host.Name)
			nodes[host.Name] = "success"
			checkNode(ctx, stage, host, &spec, req, probe, add)
			if nodes[host.Name] == "success" {
				write(host.Name + " 检查通过")
			}
		}
		if ctx.Err() != nil {
			write("检查已停止")
			f.Close()
			if err := store.Update(func(s *RunState) error { s.Interrupt(); return nil }); err != nil {
				return err
			}
			return ctx.Err()
		}
		f.Close()
		if err := store.Update(func(s *RunState) error {
			if err := s.EndStep(stage, id, false, "", nodes, failed); err != nil || failed || stage == 2 {
				return err
			}
			return s.EndStage(stage, false)
		}); err != nil {
			return err
		}
		if failed {
			event(Event{Stage: stage, Step: id, Status: "Failed"})
			return errors.New("stage_failed")
		}
		event(Event{Stage: stage, Step: id, Status: "Succeeded"})
	}
	return nil
}

func checkInstallSettings(spec *api.ClusterSpec) error {
	if spec.ControlPlaneEndpoint.IsInternalLBEnabled() && spec.ControlPlaneEndpoint.Address != "" {
		return fmt.Errorf("使用 HAProxy 时请留空 spec.controlPlaneEndpoint.address")
	}
	return nil
}
