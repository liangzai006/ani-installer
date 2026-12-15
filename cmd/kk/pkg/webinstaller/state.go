package webinstaller

import (
	"fmt"
	"sort"
	"time"
)

type Status string

const (
	Pending   Status = "Pending"
	Running   Status = "Running"
	Succeeded Status = "Succeeded"
	Failed    Status = "Failed"
)

type StateError struct {
	Code string `json:"code"`
}
type NodeState struct {
	Name    string `json:"name"`
	Status  Status `json:"status"`
	Skipped bool   `json:"skipped,omitempty"`
}
type StepState struct {
	ID              string      `json:"id"`
	Status          Status      `json:"status"`
	Skipped         bool        `json:"skipped,omitempty"`
	SafeRetry       bool        `json:"safeRetry,omitempty"`
	SkipReason      string      `json:"skipReason,omitempty"`
	Error           *StateError `json:"error,omitempty"`
	StartedAt       *time.Time  `json:"startedAt,omitempty"`
	FinishedAt      *time.Time  `json:"finishedAt,omitempty"`
	NodeObservation string      `json:"nodeObservation"`
	Nodes           []NodeState `json:"nodes,omitempty"`
}
type StageState struct {
	Number     int         `json:"number"`
	Status     Status      `json:"status"`
	Error      *StateError `json:"error,omitempty"`
	StartedAt  *time.Time  `json:"startedAt,omitempty"`
	FinishedAt *time.Time  `json:"finishedAt,omitempty"`
	Steps      []StepState `json:"steps"`
}
type ConfigLock struct {
	SHA256         string `json:"sha256"`
	TopologySHA256 string `json:"topologySHA256"`
	ArtifactPath   string `json:"artifactPath"`
	ArtifactSize   int64  `json:"artifactSize"`
	ClusterUID     string `json:"clusterUID,omitempty"`
}
type ResumeState struct {
	RequiresReconcile bool `json:"requiresReconcile"`
}

// StateSchemaVersion is the version written into state.json. Files from before
// the field existed are read as version 1, which is the same layout.
const StateSchemaVersion = 1

type RunState struct {
	SchemaVersion int          `json:"schemaVersion"`
	Status        Status       `json:"status"`
	Config        ConfigLock   `json:"config"`
	Stages        []StageState `json:"stages"`
	Error         *StateError  `json:"error,omitempty"`
	Resume        ResumeState  `json:"resume"`
}

func NewRunState(lock ConfigLock) *RunState {
	s := &RunState{SchemaVersion: StateSchemaVersion, Status: Pending, Config: lock, Stages: make([]StageState, 8)}
	for i := range s.Stages {
		s.Stages[i] = StageState{Number: i + 1, Status: Pending, Steps: []StepState{}}
	}
	for _, x := range []struct {
		stage       int
		prefix      string
		first, last int
	}{
		{1, "S", 1, 1},
		{2, "S", 2, 2}, {2, "C", 2, 3},
		{3, "D", 1, 5},
		{4, "R", 1, 1}, {4, "R", 3, 7}, {4, "P", 2, 3},
		{5, "C", 1, 1}, {5, "C", 5, 6}, {5, "C", 8, 8}, {5, "C", 10, 14}, {5, "C", 16, 29},
		{6, "C", 30, 35},
		{7, "C", 36, 37}, {7, "C", 40, 69},
		{8, "C", 70, 79},
	} {
		for i := x.first; i <= x.last; i++ {
			id := fmt.Sprintf("%s%02d", x.prefix, i)
			s.Stages[x.stage-1].Steps = append(s.Stages[x.stage-1].Steps, StepState{ID: id, Status: Pending, SafeRetry: safeRetryStep(x.stage, id), NodeObservation: "unavailable"})
		}
	}
	return s
}
func (s *RunState) checksFailed() bool {
	return s.Status == Failed && len(s.Stages) >= 3 && s.Stages[2].Status == Pending && s.Stages[1].Status != Succeeded
}

func (s *RunState) completedSteps() map[string]bool {
	completed := make(map[string]bool)
	for _, stage := range s.Stages {
		for _, step := range stage.Steps {
			if step.Status == Succeeded {
				completed[step.ID] = true
			}
		}
	}
	return completed
}

func (s *RunState) stepStage(id string) int {
	for _, stage := range s.Stages {
		for _, step := range stage.Steps {
			if step.ID == id {
				return stage.Number
			}
		}
	}
	return 0
}

func (s *RunState) BeginStage(n int) error {
	if n < 1 || n > len(s.Stages) {
		return fmt.Errorf("invalid stage")
	}
	for i := 0; i < n-1; i++ {
		if s.Stages[i].Status != Succeeded {
			return fmt.Errorf("previous stage is incomplete")
		}
	}
	for i := range s.Stages {
		if i != n-1 && s.Stages[i].Status == Running {
			return fmt.Errorf("another stage is running")
		}
		if i > n-1 && s.Stages[i].Status != Pending {
			return fmt.Errorf("later stage already started")
		}
	}
	st := &s.Stages[n-1]
	if st.Status != Pending && st.Status != Failed {
		return fmt.Errorf("stage cannot start")
	}
	now := time.Now().UTC()
	st.Status = Running
	st.StartedAt = &now
	st.FinishedAt = nil
	st.Error = nil
	s.Status = Running
	s.Error = nil
	return nil
}
func (s *RunState) BeginStep(stage int, id string) error {
	st, step, err := s.findStep(stage, id)
	if err != nil {
		return err
	}
	if st.Status != Running || (step.Status != Pending && step.Status != Failed) {
		return fmt.Errorf("step cannot start")
	}
	for i := range st.Steps {
		if st.Steps[i].Status == Running {
			return fmt.Errorf("another step is running")
		}
		if st.Steps[i].ID == id {
			break
		}
		if st.Steps[i].Status != Succeeded {
			return fmt.Errorf("previous step is incomplete")
		}
	}
	now := time.Now().UTC()
	step.Status = Running
	step.StartedAt = &now
	step.FinishedAt = nil
	step.Error = nil
	return nil
}
func (s *RunState) EndStep(stage int, id string, skip bool, reason string, nodes map[string]string, failed bool) error {
	st, step, err := s.findStep(stage, id)
	if err != nil {
		return err
	}
	if st.Status != Running || step.Status != Running {
		return fmt.Errorf("step is not running")
	}
	now := time.Now().UTC()
	step.FinishedAt = &now
	step.Skipped = skip
	step.SkipReason = reason
	step.NodeObservation = "unavailable"
	step.Nodes = nil
	for name, status := range nodes {
		switch status {
		case "success":
			step.Nodes = append(step.Nodes, NodeState{Name: name, Status: Succeeded})
		case "skipped":
			step.Nodes = append(step.Nodes, NodeState{Name: name, Status: Succeeded, Skipped: true})
		case "failed":
			step.Nodes = append(step.Nodes, NodeState{Name: name, Status: Failed})
		}
	}
	if len(step.Nodes) > 0 {
		sort.Slice(step.Nodes, func(i, j int) bool { return step.Nodes[i].Name < step.Nodes[j].Name })
		step.NodeObservation = "available"
	}
	if failed {
		step.Status = Failed
		step.Error = &StateError{Code: "module_failed"}
		st.Status = Failed
		st.FinishedAt = &now
		st.Error = &StateError{Code: "module_failed"}
		s.Status = Failed
		s.Error = &StateError{Code: "module_failed"}
	} else {
		step.Status = Succeeded
	}
	return nil
}
func (s *RunState) EndStage(stage int, failed bool) error {
	if stage < 1 || stage > len(s.Stages) {
		return fmt.Errorf("invalid stage")
	}
	st := &s.Stages[stage-1]
	if st.Status != Running {
		return fmt.Errorf("stage is not running")
	}
	now := time.Now().UTC()
	st.FinishedAt = &now
	if failed {
		st.Status = Failed
		st.Error = &StateError{Code: "stage_failed"}
		s.Status = Failed
		s.Error = &StateError{Code: "stage_failed"}
		return nil
	}
	for _, step := range st.Steps {
		if step.Status != Succeeded {
			return fmt.Errorf("stage has incomplete steps")
		}
	}
	st.Status = Succeeded
	if stage == 8 {
		s.Status = Succeeded
	}
	return nil
}
func (s *RunState) findStep(stage int, id string) (*StageState, *StepState, error) {
	if stage < 1 || stage > len(s.Stages) {
		return nil, nil, fmt.Errorf("invalid stage")
	}
	st := &s.Stages[stage-1]
	for i := range st.Steps {
		if st.Steps[i].ID == id {
			return st, &st.Steps[i], nil
		}
	}
	return nil, nil, fmt.Errorf("unknown step")
}
func (s *RunState) Interrupt() bool {
	changed := s.Status == Running
	for i := range s.Stages {
		st := &s.Stages[i]
		if st.Status == Running {
			changed = true
			st.Status = Failed
			st.Error = &StateError{Code: "interrupted"}
			now := time.Now().UTC()
			st.FinishedAt = &now
		}
		for j := range st.Steps {
			step := &st.Steps[j]
			if step.Status == Running {
				changed = true
				step.Status = Failed
				step.Error = &StateError{Code: "interrupted"}
				now := time.Now().UTC()
				step.FinishedAt = &now
			}
		}
	}
	if changed {
		s.Status = Failed
		s.Error = &StateError{Code: "interrupted"}
		s.Resume.RequiresReconcile = true
	}
	return changed
}
