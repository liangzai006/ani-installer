package webinstaller

import (
	"context"
	"errors"
	"fmt"
)

var ErrResumeBlocked = errors.New("resume requires reconciliation")

type ResumePlan struct {
	Stage             int    `json:"stage"`
	StepID            string `json:"stepID,omitempty"`
	Reason            string `json:"reason,omitempty"`
	RequiresReconcile bool   `json:"requiresReconcile"`
	verified          bool
}
type ResumeEvidence struct {
	Cluster            ClusterObservation
	VerifiedBoundaries map[string]bool
}

func safeRetryStep(id string) bool {
	switch id {
	case "D01", "R01", "P01", "P02", "C01", "C02", "C03", "C05", "C06", "C08", "C16", "C17", "C26", "C61", "C62":
		return true
	}
	return false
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
	if step.Status != Failed || !step.SafeRetry || !safeRetryStep(id) {
		return fmt.Errorf("%w: module is not marked safe for retry", ErrResumeBlocked)
	}
	return nil
}

// PlanResume never changes cluster state. VerifiedBoundaries must come from read-only inspection.
func PlanResume(s *RunState, cfg *Config, artifact, storageMode string, evidence ResumeEvidence) (ResumePlan, error) {
	if s == nil || s.Status != Failed {
		return ResumePlan{}, fmt.Errorf("%w: no interrupted run", ErrResumeBlocked)
	}
	if err := CheckConfigLock(s.Config, cfg, artifact, storageMode); err != nil {
		return ResumePlan{}, err
	}
	obs := evidence.Cluster
	if !obs.Known {
		return ResumePlan{}, fmt.Errorf("%w: cluster state unknown", ErrResumeBlocked)
	}
	if s.Config.ClusterUID != "" {
		if !obs.Exists || obs.UID == "" || obs.UID != s.Config.ClusterUID {
			return ResumePlan{}, fmt.Errorf("%w: cluster UID differs or is unavailable", ErrResumeBlocked)
		}
	} else if obs.Exists {
		return ResumePlan{}, fmt.Errorf("%w: existing cluster has no recorded UID", ErrResumeBlocked)
	}
	var stage *StageState
	for i := range s.Stages {
		if s.Stages[i].Status == Failed {
			stage = &s.Stages[i]
			break
		}
	}
	if stage == nil && s.Error != nil && s.Error.Code == "interrupted" {
		for i := range s.Stages {
			if s.Stages[i].Status == Pending {
				stage = &s.Stages[i]
				break
			}
		}
	}
	if stage == nil {
		return ResumePlan{}, fmt.Errorf("%w: failed stage unavailable", ErrResumeBlocked)
	}
	plan := ResumePlan{Stage: stage.Number, RequiresReconcile: true}
	var wasFailed bool
	var failedStep *StepState
	for _, step := range stage.Steps {
		if step.Status == Failed {
			plan.StepID = step.ID
			wasFailed = true
			copy := step
			failedStep = &copy
			break
		}
	}
	if plan.StepID == "" {
		for _, step := range stage.Steps {
			if step.Status == Pending {
				plan.StepID = step.ID
				break
			}
		}
	}
	if plan.StepID == "" {
		plan.Reason = "finish the stage after its completed modules"
		plan.verified = true
		return plan, nil
	}
	switch plan.StepID {
	case "C18", "C19", "C20", "C21":
		plan.StepID = "C17"
		plan.Reason = "etcd cache must be rebuilt at the precheck module boundary"
	case "C74":
		plan.Reason = "ModelDev is resumed at its module boundary"
	case "P02", "C15":
		plan.Reason = "image copy is resumed at its module boundary"
	case "C27":
		if !wasFailed {
			plan.StepID = "C26"
			plan.Reason = "regenerate join information in the native status module"
		}
	default:
		plan.Reason = "resume at the failed module boundary"
	}
	if (wasFailed || plan.StepID == "C17" || plan.StepID == "C26") && !evidence.VerifiedBoundaries[plan.StepID] {
		return plan, fmt.Errorf("%w: boundary %s has not been verified", ErrResumeBlocked, plan.StepID)
	}
	if wasFailed && failedStep.ID == plan.StepID && !failedStep.SafeRetry {
		return plan, fmt.Errorf("%w: module is not marked safe", ErrResumeBlocked)
	}
	if wasFailed && plan.StepID != "C17" && !safeRetryStep(plan.StepID) {
		return plan, fmt.Errorf("%w: boundary %s is not marked safe", ErrResumeBlocked, plan.StepID)
	}
	plan.verified = true
	return plan, nil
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
	completed := func(id string) bool {
		for _, stage := range snapshot.Stages {
			for _, step := range stage.Steps {
				if step.ID == id {
					return step.Status == Succeeded
				}
			}
		}
		return false
	}
	if observation.Exists && completed("C26") && plan.StepID != "C26" {
		if err := VerifyLocalCluster(ctx, e.runtimes.Cluster, observation.UID); err != nil {
			return fmt.Errorf("%w: local kubeconfig cluster is not verified", ErrResumeBlocked)
		}
	}
	options := HydrateOptions{Runtime: e.runtimes.Cluster, PipelineCache: p.PipelineCache, Observation: observation}
	if selected.prefix == "R" {
		options.Runtime = e.runtimes.Registry
		options.RegistryBinaries = completed("R03")
	} else if selected.prefix == "C" {
		options.Binaries = completed("C10")
		options.ClusterStatus = completed("C12")
		// C54 loads an identity into the original pipeline cache. A missing
		// registration cannot be silently replaced with the kube-system UID.
		options.Registration = completed("C54") || completed("C79")
	}
	if plan.StepID != "" {
		if err := Hydrate(ctx, options); err != nil {
			return fmt.Errorf("%w: %v", ErrResumeBlocked, err)
		}
	}
	if err := e.options.Store.Update(func(s *RunState) error {
		if plan.Stage < 1 || plan.Stage > len(s.Stages) {
			return ErrResumeBlocked
		}
		stage := &s.Stages[plan.Stage-1]
		reset := plan.StepID == ""
		for i := range stage.Steps {
			step := &stage.Steps[i]
			if step.ID == plan.StepID {
				reset = true
			}
			if reset && plan.StepID != "" {
				step.Status = Pending
				step.Error = nil
				step.Skipped = false
				step.SkipReason = ""
				step.StartedAt = nil
				step.FinishedAt = nil
				step.Nodes = nil
				step.NodeObservation = "unavailable"
			}
		}
		s.Resume.RequiresReconcile = false
		return nil
	}); err != nil {
		return err
	}
	restored, err := e.options.Store.Snapshot()
	if err != nil {
		return err
	}
	e.next = plan.Stage
	e.completed = map[string]bool{}
	for _, stage := range restored.Stages {
		for _, step := range stage.Steps {
			if step.Status == Succeeded {
				e.completed[step.ID] = true
			}
		}
	}
	return nil
}
