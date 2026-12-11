package webinstaller

import (
	"errors"
	"net/http"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type FieldError struct {
	Path string `json:"path"`
	Code string `json:"code"`
}

// ValidationError locates a rejected draft field for the wizard. Parser messages
// are dropped on purpose: they can quote credentials out of the document.
type ValidationError struct {
	Fields []FieldError
}

func (e *ValidationError) Error() string { return "invalid_config" }

func invalidField(path, code string) *ValidationError {
	return &ValidationError{Fields: []FieldError{{Path: path, Code: code}}}
}

func writeInvalidConfig(w http.ResponseWriter, err error) {
	body := map[string]any{"error": "invalid_config"}
	var invalid *ValidationError
	if errors.As(err, &invalid) {
		body["fields"] = invalid.Fields
	}
	writeJSON(w, 400, body)
}

var roleRange = regexp.MustCompile(`\[(\d+):(\d+)\]`)

func validDraft(d Draft, needArtifact bool) (*Config, error) {
	cfg, err := ParseConfig([]byte(d.YAML))
	if err != nil {
		return nil, invalidField("yaml", "invalid_yaml")
	}
	if d.StorageMode != "ceph" && d.StorageMode != "local" {
		return nil, invalidField("storageMode", "invalid_storage")
	}
	if needArtifact {
		spec := cfg.Cluster.Spec
		hosts := make(map[string]bool, len(spec.Hosts))
		for _, host := range spec.Hosts {
			if host.Name == "" || hosts[host.Name] {
				return nil, invalidField("spec.hosts", "invalid_hosts")
			}
			hosts[host.Name] = true
		}
		roles := make([]string, 0, len(spec.RoleGroups))
		for role := range spec.RoleGroups {
			roles = append(roles, role)
		}
		sort.Strings(roles)
		for _, role := range roles {
			path := "spec.roleGroups." + role
			for _, member := range spec.RoleGroups[role] {
				if hosts[member] {
					continue
				}
				match := roleRange.FindStringSubmatch(member)
				if len(match) != 3 {
					return nil, invalidField(path, "invalid_role_host")
				}
				first, e1 := strconv.Atoi(match[1])
				last, e2 := strconv.Atoi(match[2])
				if e1 != nil || e2 != nil || last < first || last-first >= len(hosts) {
					return nil, invalidField(path, "invalid_role_host")
				}
				prefix := strings.SplitN(member, match[0], 2)[0]
				for n := first; n <= last; n++ {
					if !hosts[prefix+strconv.Itoa(n)] {
						return nil, invalidField(path, "invalid_role_host")
					}
				}
			}
		}
		if len(spec.Hosts) == 0 {
			return nil, invalidField("spec.hosts", "nodes_required")
		}
		if len(spec.RoleGroups["master"]) == 0 && len(spec.RoleGroups["control-plane"]) == 0 {
			return nil, invalidField("spec.roleGroups.control-plane", "nodes_required")
		}
		if (spec.Etcd.Type == "" || spec.Etcd.Type == "kubekey") && len(spec.RoleGroups["etcd"]) == 0 {
			return nil, invalidField("spec.roleGroups.etcd", "etcd_required")
		}
		if d.InitializeRegistry && len(spec.RoleGroups["registry"]) == 0 {
			return nil, invalidField("spec.roleGroups.registry", "registry_node_required")
		}
		if d.Artifact == "" {
			return nil, invalidField("artifact", "artifact_required")
		}
		if _, err = MakeConfigLock(cfg, d.Artifact, d.StorageMode); err != nil {
			return nil, invalidField("artifact", "artifact_unavailable")
		}
	}
	return cfg, nil
}
func (s *Server) getConfig(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	d, err := s.draft()
	s.mu.Unlock()
	if err != nil {
		writeError(w, 500, "config_unavailable")
		return
	}
	cfg, err := ParseConfig([]byte(d.YAML))
	if err != nil {
		writeError(w, 500, "config_unavailable")
		return
	}
	d.YAML, err = scrubYAML(d.YAML)
	if err != nil {
		writeError(w, 500, "config_unavailable")
		return
	}
	d.Artifact = newRedactor(cfg).line(d.Artifact)
	writeJSON(w, 200, d)
}
func (s *Server) putConfig(w http.ResponseWriter, r *http.Request) {
	var d Draft
	if decodeJSON(r, &d) != nil {
		writeError(w, 400, "invalid_config")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if active, _ := s.worker.active(); active || s.preflightRunning {
		writeError(w, 409, "workdir_locked")
		return
	}
	lock, err := AcquireWorkLock(s.opts.WorkDir)
	if err != nil {
		writeError(w, 409, "workdir_locked")
		return
	}
	defer lock.Close()
	old, err := s.draft()
	if err != nil {
		writeError(w, 500, "config_unavailable")
		return
	}
	d.YAML, err = mergeMasked(d.YAML, old.YAML)
	if err != nil {
		writeError(w, 400, "invalid_config")
		return
	}
	cfg, err := validDraft(d, false)
	if err != nil {
		writeError(w, 400, "invalid_config")
		return
	}
	state, err := ReadState(s.opts.WorkDir)
	if err != nil {
		writeError(w, 500, "state_unavailable")
		return
	}
	if state != nil {
		if err = CheckConfigLock(state.Config, cfg, d.Artifact, d.StorageMode); err != nil {
			writeError(w, 409, "topology_locked")
			return
		}
	}
	if err = saveDraft(s.opts.WorkDir, d); err != nil {
		writeError(w, 500, "config_unavailable")
		return
	}
	if !reflect.DeepEqual(old, d) {
		s.reports = map[string]*preflightReport{}
	}
	writeJSON(w, 200, map[string]bool{"saved": true})
}
func (s *Server) validateConfig(w http.ResponseWriter, r *http.Request) {
	var d Draft
	if decodeJSON(r, &d) != nil {
		writeError(w, 400, "invalid_config")
		return
	}
	s.mu.Lock()
	old, err := s.draft()
	s.mu.Unlock()
	if err != nil {
		writeError(w, 500, "config_unavailable")
		return
	}
	d.YAML, err = mergeMasked(d.YAML, old.YAML)
	if err != nil {
		writeInvalidConfig(w, invalidField("yaml", "invalid_yaml"))
		return
	}
	cfg, err := validDraft(d, true)
	if err != nil {
		writeInvalidConfig(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"valid": true, "sha256": cfg.SHA256})
}
func (s *Server) startPreflight(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if active, _ := s.worker.active(); active || s.preflightRunning {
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
	configLock, err := MakeConfigLock(cfg, d.Artifact, d.StorageMode)
	if err != nil {
		s.mu.Unlock()
		writeError(w, 400, "artifact_unavailable")
		return
	}
	lock, err := AcquireWorkLock(s.opts.WorkDir)
	if err != nil {
		s.mu.Unlock()
		writeError(w, 409, "workdir_locked")
		return
	}
	id, err := newID()
	if err != nil {
		lock.Close()
		s.mu.Unlock()
		writeError(w, 500, "preflight_unavailable")
		return
	}
	report := &preflightReport{ID: id, Status: "Running", ConfigSHA: cfg.SHA256, TopologySHA: configLock.TopologySHA256, DraftSHA: draftHash(d)}
	s.reports[id] = report
	s.preflightRunning = true
	s.mu.Unlock()
	go func() {
		findings := s.opts.Preflight(cfg, PreflightOptions{Artifact: d.Artifact, StorageMode: d.StorageMode, Ports: d.Ports, InitializeRegistry: d.InitializeRegistry})
		redact := newRedactor(cfg)
		passed := true
		for i := range findings {
			if findings[i].Severity == "Error" {
				passed = false
			}
			findings[i].Evidence = redact.line(findings[i].Evidence)
			findings[i].Node = redact.line(findings[i].Node)
			findings[i].Check = redact.line(findings[i].Check)
			findings[i].Remedy = redact.line(findings[i].Remedy)
		}
		// Release the work directory before reporting completion, so a user who
		// starts the installation immediately cannot collide with this lock.
		_ = lock.Close()
		s.mu.Lock()
		report.Findings = findings
		report.Passed = passed
		report.Status = "Succeeded"
		if !passed {
			report.Status = "Failed"
		}
		s.preflightRunning = false
		s.mu.Unlock()
	}()
	writeJSON(w, 202, map[string]string{"id": id, "status": "Running"})
}
func (s *Server) getPreflight(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	report, ok := s.reports[r.PathValue("id")]
	if !ok {
		s.mu.Unlock()
		writeError(w, 404, "preflight_not_found")
		return
	}
	copy := *report
	copy.Findings = append([]Finding(nil), report.Findings...)
	s.mu.Unlock()
	writeJSON(w, 200, copy)
}
func (s *Server) getRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.hasRun(id) {
		writeError(w, 404, "run_not_found")
		return
	}
	state, err := ReadState(s.opts.WorkDir)
	if err != nil {
		writeError(w, 500, "state_unavailable")
		return
	}
	active, stopping := s.worker.active()
	state = s.safeState(state)
	writeJSON(w, 200, map[string]any{"id": id, "state": state, "active": active, "cancellationRequested": stopping})
}
func (s *Server) stopRun(w http.ResponseWriter, r *http.Request) {
	if !s.hasRun(r.PathValue("id")) {
		writeError(w, 404, "run_not_found")
		return
	}
	if err := s.worker.stop(); err != nil {
		writeError(w, 409, "worker_not_running")
		return
	}
	writeJSON(w, 202, map[string]any{"cancellationRequested": true, "remoteTerminationConfirmed": false})
}
func (s *Server) waitAccepted(w http.ResponseWriter, r *http.Request, id string, ch <-chan string) {
	select {
	case result := <-ch:
		switch result {
		case "accepted":
			writeJSON(w, 202, map[string]string{"id": id, "status": "Running"})
		case "resume_blocked":
			writeJSON(w, 409, map[string]string{"error": "resume_blocked", "reason": "remote_state_or_module_not_verified"})
		case "workdir_locked", "topology_changed":
			writeError(w, 409, result)
		case "configuration_invalid", "artifact_unavailable", "preflight_failed":
			writeError(w, 400, result)
		default:
			writeError(w, 500, "worker_failed")
		}
	case <-r.Context().Done():
		return
	}
}
