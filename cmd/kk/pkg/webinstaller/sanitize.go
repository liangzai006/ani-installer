package webinstaller

func (s *Server) safeState(state *RunState) *RunState {
	if state == nil {
		return nil
	}
	s.mu.Lock()
	d, err := s.draft()
	s.mu.Unlock()
	var redact *redactor
	if err == nil {
		if cfg, e := ParseConfig([]byte(d.YAML)); e == nil {
			redact = newRedactor(cfg)
		}
	}
	safe := func(v string) string {
		if redact == nil {
			return "[REDACTED]"
		}
		return redact.line(v)
	}
	state.Config.ArtifactPath = safe(state.Config.ArtifactPath)
	state.Config.ClusterUID = safe(state.Config.ClusterUID)
	if state.Error != nil {
		state.Error.Code = safe(state.Error.Code)
	}
	for i := range state.Stages {
		stage := &state.Stages[i]
		if stage.Error != nil {
			stage.Error.Code = safe(stage.Error.Code)
		}
		for j := range stage.Steps {
			step := &stage.Steps[j]
			step.ID = safe(step.ID)
			step.SkipReason = safe(step.SkipReason)
			if step.Error != nil {
				step.Error.Code = safe(step.Error.Code)
			}
			for k := range step.Nodes {
				step.Nodes[k].Name = safe(step.Nodes[k].Name)
			}
		}
	}
	return state
}
