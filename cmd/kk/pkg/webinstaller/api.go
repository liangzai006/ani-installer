package webinstaller

import (
	"errors"
	"net/http"
	"os"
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
	d, err := readDraft(s.opts.WorkDir)
	s.mu.Unlock()
	fresh := os.IsNotExist(err)
	if fresh {
		d, err = defaultDraft()
	}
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
	// Identify the factory entry so the browser can use its public default when
	// the operator chooses a new registry. Saved credentials remain masked.
	var templateRegistry string
	if fresh {
		templateRegistry = cfg.Cluster.Spec.Registry.PrivateRegistry
	}
	writeJSON(w, 200, struct {
		configForm
		TemplateRegistry string `json:"templateRegistry,omitempty"`
	}{d.configForm, templateRegistry})
}
func (s *Server) putConfig(w http.ResponseWriter, r *http.Request) {
	var form configForm
	if decodeJSON(r, &form) != nil {
		writeError(w, 400, "invalid_config")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancelInstall != nil || s.ctx.Err() != nil {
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
	d := old
	d.configForm = form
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
	if state != nil && !state.checksFailed() {
		if err = CheckConfigLock(state.Config, cfg, d.Artifact, d.StorageMode); err != nil {
			writeError(w, 409, "topology_locked")
			return
		}
	}
	if err = saveDraft(s.opts.WorkDir, d); err != nil {
		writeError(w, 500, "config_unavailable")
		return
	}
	writeJSON(w, 200, map[string]bool{"saved": true})
}
func (s *Server) validateConfig(w http.ResponseWriter, r *http.Request) {
	var form configForm
	if decodeJSON(r, &form) != nil {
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
	d := old
	d.configForm = form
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
func (s *Server) getRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.hasRun(id) {
		writeError(w, 404, "run_not_found")
		return
	}
	active, stopping := s.installationStatus()
	state, err := ReadState(s.opts.WorkDir)
	if err != nil {
		writeError(w, 500, "state_unavailable")
		return
	}
	if state == nil && !active {
		writeError(w, 404, "run_not_found")
		return
	}
	state = s.safeState(state)
	writeJSON(w, 200, map[string]any{"id": id, "state": state, "active": active, "cancellationRequested": stopping})
}
func (s *Server) stopRun(w http.ResponseWriter, r *http.Request) {
	if !s.hasRun(r.PathValue("id")) {
		writeError(w, 404, "run_not_found")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancelInstall == nil {
		writeError(w, 409, "worker_not_running")
		return
	}
	s.stopping = true
	s.cancelInstall()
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
		case "configuration_invalid", "artifact_unavailable":
			writeError(w, 400, result)
		default:
			writeError(w, 500, "worker_failed")
		}
	case <-r.Context().Done():
		return
	}
}
