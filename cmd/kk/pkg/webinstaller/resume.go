package webinstaller

import (
	"context"
	"errors"
	"fmt"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/clusteridentity"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/cache"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/etcd"
)

var ErrResumeBlocked = errors.New("resume requires reconciliation")

type ResumePlan struct {
	Stage             int    `json:"stage"`
	StepID            string `json:"stepID,omitempty"`
	Reason            string `json:"reason,omitempty"`
	RequiresReconcile bool   `json:"requiresReconcile"`
	verified          bool
}

// Legacy LocalPV has no Web module anymore. S01 and S02 use the editable
// preflight flow and the same Continue button as the installation stages.
func safeRetryStep(stage int, id string) bool {
	return (stage >= 3 && id != "C39") || id == "C02" || id == "C03"
}

// CanRetryStep checks an explicitly requested single-module retry.
func CanRetryStep(s *RunState, stage int, id string) error {
	if s == nil || s.Status == Running || s.Resume.RequiresReconcile {
		return ErrResumeBlocked
	}
	_, step, err := s.findStep(stage, id)
	if err != nil {
		return err
	}
	if step.Status != Failed || !step.SafeRetry || !safeRetryStep(stage, id) {
		return fmt.Errorf("%w: module is not marked safe for retry", ErrResumeBlocked)
	}
	return nil
}

// PlanResume locates the first unfinished module in the original installation.
func PlanResume(s *RunState, cfg *Config, artifact, storageMode string, obs ClusterObservation) (ResumePlan, error) {
	if s == nil || s.Status != Failed {
		return ResumePlan{}, fmt.Errorf("%w: no interrupted run", ErrResumeBlocked)
	}
	if err := CheckConfigLock(s.Config, cfg, artifact, storageMode); err != nil {
		return ResumePlan{}, err
	}
	if !obs.Known {
		return ResumePlan{}, fmt.Errorf("%w: cluster state unknown", ErrResumeBlocked)
	}
	if s.Config.ClusterUID != "" {
		if !obs.Exists || obs.UID == "" || obs.UID != s.Config.ClusterUID {
			return ResumePlan{}, fmt.Errorf("%w: cluster UID differs or is unavailable", ErrResumeBlocked)
		}
	} else if obs.Exists {
		return ResumePlan{}, fmt.Errorf("%w: existing cluster has no recorded UID", ErrResumeBlocked)
	} else if _, init, err := s.findStep(5, "C24"); err == nil && init.Status == Succeeded {
		return ResumePlan{}, fmt.Errorf("%w: initialized control plane unavailable", ErrResumeBlocked)
	}
	for _, stage := range s.Stages {
		if stage.Status == Succeeded {
			continue
		}
		if stage.Status != Failed && !(stage.Status == Pending && s.Error != nil && s.Error.Code == "interrupted") {
			return ResumePlan{}, fmt.Errorf("%w: failed stage unavailable", ErrResumeBlocked)
		}
		plan := ResumePlan{Stage: stage.Number, RequiresReconcile: true}
		for _, step := range stage.Steps {
			if step.Status == Succeeded {
				continue
			}
			if step.Status == Failed && (!step.SafeRetry || !safeRetryStep(stage.Number, step.ID)) {
				return plan, fmt.Errorf("%w: module %s cannot be retried", ErrResumeBlocked, step.ID)
			}
			plan.StepID = step.ID
			break
		}
		plan.verified = true
		return plan, nil
	}
	return ResumePlan{}, fmt.Errorf("%w: no unfinished stage", ErrResumeBlocked)
}

// RestoreExecutor installs read-only cache data and rewinds only the verified module boundary.
func RestoreExecutor(ctx context.Context, e *Executor, snapshot *RunState, plan ResumePlan, observation ClusterObservation) error {
	if e == nil || e.options.Store == nil || snapshot == nil || !plan.verified {
		return fmt.Errorf("resume executor unavailable")
	}
	sections := e.stages[plan.Stage]
	var selected *managedPipeline
	for _, section := range sections {
		for i := section.start; i < section.end; i++ {
			if fmt.Sprintf("%s%02d", section.source.prefix, i+1) == plan.StepID {
				selected = section.source
			}
		}
	}
	if selected == nil && plan.StepID == "" && len(sections) > 0 {
		selected = sections[0].source
	}
	if selected == nil {
		return fmt.Errorf("%w: module boundary unavailable", ErrResumeBlocked)
	}
	p := selected.pipeline
	if p.PipelineCache == nil {
		if err := p.Init(); err != nil {
			return err
		}
	}
	completed := snapshot.completedSteps()
	if observation.Exists && completed["C26"] {
		if err := VerifyLocalCluster(ctx, e.runtimes.Cluster, observation.UID); err != nil {
			return fmt.Errorf("%w: local kubeconfig cluster is not verified", ErrResumeBlocked)
		}
	}
	options := HydrateOptions{Runtime: e.runtimes.Cluster, PipelineCache: p.PipelineCache, Observation: observation}
	if selected.prefix == "R" {
		options.Runtime = e.runtimes.Registry
		options.RegistryBinaries = completed["R03"]
	} else if selected.prefix == "C" {
		options.Binaries = completed["C10"]
		options.ClusterStatus = completed["C12"]
		options.Registration = completed["C79"]
		// Before Governance registers the cluster, reload the same identity as C54.
		if completed["C54"] && !options.Registration {
			identity, err := clusteridentity.ReadRuntime(options.Runtime)
			if err != nil {
				return fmt.Errorf("%w: %v", ErrResumeBlocked, err)
			}
			p.PipelineCache.Set("ani-cluster-identity", identity)
		}
	}
	if err := Hydrate(ctx, options); err != nil {
		return fmt.Errorf("%w: %v", ErrResumeBlocked, err)
	}

	// Only refresh transient inputs lost with the previous worker. Do not
	// replay successful certificate, binary or cluster installation steps.
	var refresh string
	switch plan.StepID {
	case "C06":
		refresh = "C05" // host cache for the installation confirmation
	case "C27":
		refresh = "C26" // native status module supplies fresh join credentials
	case "C18", "C19", "C20":
		_, precheck, err := snapshot.findStep(plan.Stage, "C17")
		if err != nil {
			return err
		}
		if !precheck.Skipped {
			check := &etcd.PreCheckModule{}
			check.Default(p.Runtime, p.PipelineCache, cache.NewCache())
			check.AutoAssert()
			check.Init()
			if result := p.RunModule(check); result.IsFailed() {
				return fmt.Errorf("%w: etcd status unavailable", ErrResumeBlocked)
			}
			if plan.StepID == "C20" {
				// C19 also computed the client endpoints in memory.
				address := &etcd.GenerateAccessAddress{}
				address.Init(nil, p.PipelineCache)
				address.AutoAssert(p.Runtime)
				if err := address.Execute(p.Runtime); err != nil {
					return fmt.Errorf("%w: %v", ErrResumeBlocked, err)
				}
			}
		}
	}
	if err := e.options.Store.Update(func(s *RunState) error {
		if plan.Stage < 1 || plan.Stage > len(s.Stages) {
			return ErrResumeBlocked
		}
		for i := range s.Stages[plan.Stage-1].Steps {
			step := &s.Stages[plan.Stage-1].Steps[i]
			if step.ID == plan.StepID || step.ID == refresh {
				*step = StepState{ID: step.ID, Status: Pending, SafeRetry: step.SafeRetry, NodeObservation: "unavailable"}
			}
		}
		s.Resume.RequiresReconcile = false
		return nil
	}); err != nil {
		return err
	}
	delete(completed, refresh)
	e.next = plan.Stage
	e.completed = completed
	return nil
}
