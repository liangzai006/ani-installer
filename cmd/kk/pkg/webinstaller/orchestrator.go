package webinstaller

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/cache"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/logger"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/module"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/pipeline"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/task"
	"github.com/sirupsen/logrus"
)

type Runtimes struct{ Dependencies, Registry, Images, Cluster *common.KubeRuntime }
type StepResult struct {
	ID              string            `json:"id"`
	Status          string            `json:"status"`
	Skipped         bool              `json:"skipped,omitempty"`
	SkipReason      string            `json:"skipReason,omitempty"`
	NodeObservation string            `json:"nodeObservation"`
	Nodes           map[string]string `json:"nodes,omitempty"`
	Error           string            `json:"error,omitempty"`
	Started         time.Time         `json:"started,omitempty"`
	Finished        time.Time         `json:"finished,omitempty"`
}
type Event struct {
	Stage  int    `json:"stage"`
	Step   string `json:"step,omitempty"`
	Status string `json:"status,omitempty"`
	Line   string `json:"line,omitempty"`
}
type ExecutorOptions struct {
	Artifact, WorkDir, LogDir string
	StorageMode               string
	InitializeRegistry        bool
	OnEvent                   func(Event)
	Readiness                 func(context.Context, *common.KubeRuntime) error
	Store                     *Store
	ObserveCluster            func(context.Context, *common.KubeRuntime) (ClusterObservation, error)
}
type managedPipeline struct {
	pipeline *pipeline.Pipeline
	modules  []module.Module
	prefix   string
}
type Executor struct {
	options   ExecutorOptions
	runtimes  Runtimes
	stages    map[int][]stageSection
	next      int
	completed map[string]bool
	mu        sync.Mutex
}
type stageSection struct {
	source     *managedPipeline
	start, end int
	skip       bool
}

var executionLock sync.Mutex

type moduleLogHook struct{ write func(string) }

func (h moduleLogHook) Levels() []logrus.Level { return logrus.AllLevels }
func (h moduleLogHook) Fire(entry *logrus.Entry) error {
	// Native localexec reports the completed command's output in one entry.
	if output, ok := strings.CutPrefix(entry.Message, "stdout: [LocalHost]\n"); ok {
		for _, line := range strings.Split(strings.TrimSuffix(output, "\n"), "\n") {
			h.write(strings.TrimSuffix(line, "\r"))
		}
		return nil
	}
	line, err := entry.String()
	if err == nil {
		for _, part := range strings.Split(strings.TrimSuffix(line, "\n"), "\n") {
			h.write(strings.TrimSuffix(part, "\r"))
		}
	}
	return err
}

func fillTaskDescriptions(m module.Module) {
	tasks, ok := m.(interface{ GetTasks() []task.Interface })
	if !ok {
		return
	}
	for _, entry := range tasks.GetTasks() {
		if entry.GetDesc() != "" {
			continue
		}
		switch t := entry.(type) {
		case *task.LocalTask:
			t.Desc = t.Name
		case *task.RemoteTask:
			t.Desc = t.Name
		}
	}
}

func captureModuleLogs(write func(string)) func() {
	if logger.Log == nil {
		return func() {}
	}
	l, ok := logger.Log.FieldLogger.(*logrus.Logger)
	if !ok {
		return func() {}
	}
	old := l.ReplaceHooks(make(logrus.LevelHooks))
	hooks := make(logrus.LevelHooks, len(old))
	for level, entries := range old {
		hooks[level] = append([]logrus.Hook(nil), entries...)
	}
	for _, level := range logrus.AllLevels {
		hooks[level] = append(hooks[level], moduleLogHook{write: write})
	}
	l.ReplaceHooks(hooks)
	return func() { l.ReplaceHooks(old) }
}

// NewExecutor builds the native stages after the initial Web checks.
func NewExecutor(r Runtimes, o ExecutorOptions) (*Executor, error) {
	if o.Store == nil {
		return nil, fmt.Errorf("state store is required")
	}
	if r.Dependencies == nil || r.Registry == nil || r.Images == nil || r.Cluster == nil {
		return nil, fmt.Errorf("four pipeline runtimes are required")
	}
	if r.Cluster.Arg.OnlyEtcd {
		return nil, fmt.Errorf("only-etcd is not supported by the web installer")
	}
	if r.Dependencies == r.Registry || r.Dependencies == r.Images || r.Dependencies == r.Cluster || r.Registry == r.Images || r.Registry == r.Cluster || r.Images == r.Cluster {
		return nil, fmt.Errorf("each pipeline requires its own runtime")
	}
	if o.Readiness == nil {
		o.Readiness = ClusterReadiness
	}
	if o.ObserveCluster == nil {
		o.ObserveCluster = ObserveRuntimeCluster
	}
	if o.StorageMode != "" {
		for _, rt := range []*common.KubeRuntime{r.Dependencies, r.Registry, r.Images, r.Cluster} {
			rt.Arg.StorageMode = o.StorageMode
		}
	}
	r.Dependencies.Arg.Artifact = o.Artifact
	r.Registry.Arg.Artifact = ""
	r.Images.Arg.Artifact = ""
	r.Images.Arg.ImagesDir = filepath.Join(o.WorkDir, "images")
	r.Cluster.Arg.Artifact = ""
	r.Cluster.Arg.SkipConfirmCheck = true
	create := func(name, prefix string, rt *common.KubeRuntime, modules []module.Module) *managedPipeline {
		return &managedPipeline{pipeline: &pipeline.Pipeline{Name: name, Runtime: rt, SkipPrintLogo: true}, modules: modules, prefix: prefix}
	}
	dep := create("InitDependenciesPipeline", "D", r.Dependencies, dependenciesModules(r.Dependencies))
	// Keep native step IDs stable when Web omits a module.
	reg := create("InitRegistryPipeline", "R", r.Registry, slices.Insert(registryModules(r.Registry), 1, nil))
	push := create("ArtifactImagesPushPipeline", "P", r.Images, slices.Insert(pushModules(r.Images), 0, nil))
	modules := slices.Insert(createModules(r.Cluster), 3, nil)
	modules = slices.Insert(modules, 6, nil)
	modules = slices.Insert(modules, 8, nil)
	modules = slices.Insert(modules, 14, nil)
	modules = slices.Insert(modules, 37, nil, nil)
	cluster := create("CreateClusterPipeline", "C", r.Cluster, modules)
	state, err := o.Store.Snapshot()
	if err != nil {
		return nil, err
	}
	afterChecks, beforeStorage := 4, 37
	if state != nil && state.stepStage("D06") == 3 {
		// Older runs still expect the four script steps. Skip them on resume.
		dep.modules = append(dep.modules, nil)
		cluster.modules = append(cluster.modules, nil)
		afterChecks, beforeStorage = 3, 38
	}
	end := func(n int) int {
		if n > len(cluster.modules) {
			return len(cluster.modules)
		}
		return n
	}
	section := func(start, stop int) stageSection {
		return stageSection{source: cluster, start: end(start), end: end(stop)}
	}
	stages := map[int][]stageSection{
		3: {{source: dep, start: 0, end: len(dep.modules)}},
		4: {
			{source: reg, end: 1, skip: !o.InitializeRegistry},
			{source: reg, start: 2, end: len(reg.modules), skip: !o.InitializeRegistry},
			{source: push, start: 1, end: len(push.modules)},
		},
		5: {section(0, 3), section(afterChecks, 6), section(7, 8), section(9, 14), section(15, 29)},
		6: {section(29, 35)},
		7: {section(35, beforeStorage), section(39, 69)},
		8: {section(69, len(cluster.modules))},
	}
	next := 3
	if state != nil && state.stepStage("C09") == 5 {
		// Older plans include skipped repository and image push steps.
		stages[5] = append(stages[5][:2], section(7, 29))
	} else if state != nil && state.stepStage("C14") == 0 {
		stages[5][3].end = 13
	}
	if state != nil && state.stepStage("R02") == 4 {
		// Older runs recorded R02, P01 and C07 as skipped unpack steps.
		stages[4][1].start = 1
		stages[4][2].start = 0
		stages[5][2].start = 6
	}
	if r.Cluster.Arg.StorageMode == "local" {
		if state == nil {
			return nil, fmt.Errorf("%w: Web no longer installs OpenEBS LocalPV", ErrResumeBlocked)
		}
		_, step, err := state.findStep(7, "C39")
		if err != nil || step.Status != Succeeded || step.Skipped {
			return nil, fmt.Errorf("%w: the prior Web version is required to finish OpenEBS LocalPV installation", ErrResumeBlocked)
		}
	}
	if state != nil && state.stepStage("C39") == 7 {
		stages[7] = []stageSection{section(35, 69)}
	}
	completed := make(map[string]bool)
	if state != nil && state.stepStage("C02") == 2 {
		stages[2] = []stageSection{section(1, 3)}
		stages[5][0].end = 1
		if state.Stages[1].Status == Running {
			next = 2
			completed = state.completedSteps()
		}
	}
	return &Executor{options: o, runtimes: r, next: next, completed: completed, stages: stages}, nil
}

// RunStage executes one stage at a time; a failure leaves it available to retry.
func (e *Executor) RunStage(ctx context.Context, stage int) ([]StepResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if stage < 2 || stage > 8 || stage != e.next {
		return nil, fmt.Errorf("expected stage %d, got %d", e.next, stage)
	}
	if e.options.Store != nil {
		snapshot, err := e.options.Store.Snapshot()
		if err != nil {
			return nil, err
		}
		if snapshot != nil && snapshot.Resume.RequiresReconcile {
			return nil, ErrResumeBlocked
		}
		if snapshot != nil && snapshot.Stages[stage-1].Status == Failed {
			for _, step := range snapshot.Stages[stage-1].Steps {
				if step.Status == Failed {
					if err := CanRetryStep(snapshot, stage, step.ID); err != nil {
						return nil, err
					}
				}
			}
		}
	}
	executionLock.Lock()
	defer executionLock.Unlock()
	// The initial Web check S02 has already opened stage 2.
	if e.options.Store != nil && stage != 2 {
		if err := e.options.Store.Update(func(s *RunState) error { return s.BeginStage(stage) }); err != nil {
			return nil, err
		}
	}
	var results []StepResult
	for _, section := range e.stages[stage] {
		p := section.source.pipeline
		if !section.skip && p.PipelineCache == nil {
			if err := p.Init(); err != nil {
				if e.options.Store != nil {
					_ = e.options.Store.Update(func(s *RunState) error { return s.EndStage(stage, true) })
				}
				return results, err
			}
		}
		for i := section.start; i < section.end; i++ {
			if err := ctx.Err(); err != nil {
				return results, err
			}
			id := fmt.Sprintf("%s%02d", section.source.prefix, i+1)
			if e.completed[id] {
				continue
			}
			m := section.source.modules[i]
			skip := section.skip || m == nil || m.IsSkip()
			r := StepResult{ID: id, Started: time.Now(), NodeObservation: "unavailable"}
			if e.options.Store != nil {
				if err := e.options.Store.Update(func(s *RunState) error { return s.BeginStep(stage, id) }); err != nil {
					return results, err
				}
			}
			if skip {
				r.Status = "Succeeded"
				r.Skipped = true
				if section.skip {
					r.SkipReason = "registry_not_initialized"
				} else {
					r.SkipReason = "native_skip_condition"
				}
			} else {
				e.emit(Event{Stage: stage, Step: id, Status: "Running"})
				f, err := openStepLog(e.options.LogDir, stage, id)
				if err != nil {
					if e.options.Store != nil {
						_ = e.options.Store.Update(func(s *RunState) error { return s.EndStep(stage, id, false, "", nil, true) })
					}
					return results, fmt.Errorf("module log unavailable")
				}
				var mu sync.Mutex
				closed := false
				write := func(line string) {
					mu.Lock()
					defer mu.Unlock()
					if closed {
						return
					}
					fmt.Fprintln(f, line)
					e.emit(Event{Stage: stage, Step: id, Line: line})
				}
				restoreLogs := captureModuleLogs(write)
				output := &stepLogWriter{publish: write}
				rt, _ := p.Runtime.(*common.KubeRuntime)
				if rt != nil {
					rt.InstallOutput = output
				}
				moduleCache := cache.NewCache()
				m.Default(p.Runtime, p.PipelineCache, moduleCache)
				m.AutoAssert()
				m.Init()
				fillTaskDescriptions(m)
				result := p.RunModule(m)
				hookErr := m.CallPostHook(result)
				if hookErr != nil {
					logger.Log.Errorf("Module post-hook failed: %v", hookErr)
				}
				moduleCache.Clean()
				if rt != nil {
					rt.InstallOutput = nil
				}
				output.finish()
				restoreLogs()
				mu.Lock()
				closed = true
				f.Close()
				mu.Unlock()
				r.Nodes = map[string]string{}
				for name, host := range result.HostResults {
					r.Nodes[name] = host.GetStatus().String()
				}
				if len(r.Nodes) > 0 {
					r.NodeObservation = "available"
				}
				if result.IsFailed() {
					r.Status = "Failed"
					r.Error = "module_failed"
				} else if hookErr != nil {
					r.Status = "Failed"
					r.Error = "module_failed"
				} else {
					r.Status = "Succeeded"
				}
			}
			r.Finished = time.Now()
			if e.options.Store != nil {
				if err := e.options.Store.Update(func(s *RunState) error {
					return s.EndStep(stage, id, r.Skipped, r.SkipReason, r.Nodes, r.Status == "Failed")
				}); err != nil {
					return results, err
				}
			}
			results = append(results, r)
			e.emit(Event{Stage: stage, Step: id, Status: r.Status})
			if r.Status == "Failed" {
				return results, fmt.Errorf("%s: %s", id, r.Error)
			}
			if e.options.Store != nil && id == "C24" && !r.Skipped {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				observation, err := e.options.ObserveCluster(ctx, e.runtimes.Cluster)
				cancel()
				if err != nil || !observation.Known || !observation.Exists || observation.UID == "" {
					_ = e.options.Store.Update(func(s *RunState) error { return s.EndStage(stage, true) })
					return results, fmt.Errorf("cluster UID unavailable")
				}
				if err := e.options.Store.Update(func(s *RunState) error {
					if s.Config.ClusterUID != "" && s.Config.ClusterUID != observation.UID {
						return ErrTopologyChanged
					}
					s.Config.ClusterUID = observation.UID
					return nil
				}); err != nil {
					return results, err
				}
			}
			e.completed[id] = true
		}
		if section.end == len(section.source.modules) && p.PipelineCache != nil {
			p.PipelineCache.Clean()
			for _, host := range p.Runtime.GetAllHosts() {
				p.Runtime.GetConnector().Close(host)
			}
			if p.SpecHosts != len(p.Runtime.GetAllHosts()) {
				if e.options.Store != nil {
					_ = e.options.Store.Update(func(s *RunState) error { return s.EndStage(stage, true) })
				}
				return results, fmt.Errorf("%s: host set changed during execution", p.Name)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return results, err
	}
	if stage == 6 && !e.runtimes.Cluster.Arg.OnlyEtcd {
		if e.options.Readiness == nil {
			if e.options.Store != nil {
				_ = e.options.Store.Update(func(s *RunState) error { return s.EndStage(stage, true) })
			}
			return results, fmt.Errorf("stage 6 readiness gate is required")
		}
		if err := e.options.Readiness(ctx, e.runtimes.Cluster); err != nil {
			if ctx.Err() != nil {
				return results, ctx.Err()
			}
			if e.options.Store != nil {
				_ = e.options.Store.Update(func(s *RunState) error { return s.EndStage(stage, true) })
			}
			return results, fmt.Errorf("readiness gate failed")
		}
	}
	if e.options.Store != nil {
		if err := e.options.Store.Update(func(s *RunState) error { return s.EndStage(stage, false) }); err != nil {
			return results, err
		}
	}
	e.next++
	return results, nil
}
func (e *Executor) emit(event Event) {
	if e.options.OnEvent != nil {
		e.options.OnEvent(event)
	}
}
func openStepLog(logDir string, stage int, id string) (io.WriteCloser, error) {
	dir := filepath.Join(logDir, fmt.Sprintf("stage-%d", stage))
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return os.OpenFile(filepath.Join(dir, id+".log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
}
