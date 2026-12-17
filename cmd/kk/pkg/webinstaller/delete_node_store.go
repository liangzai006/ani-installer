package webinstaller

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/plugins/storage"
	"gopkg.in/yaml.v3"
)

type deleteRequest struct {
	ClusterUID      string `json:"clusterUID"`
	Node            string `json:"node"`
	SkipNodeCleanup bool   `json:"skipNodeCleanup"`
}

type deleteState struct {
	RunState
	deleteRequest
	storage.CephRemovalInfo
	ID         string `json:"id"`
	NodeUID    string `json:"nodeUID"`
	FromDraft  bool   `json:"fromDraft"`
	LegacyLogs bool   `json:"legacyLogs,omitempty"`
}

func (s *deleteState) logStep(id string) string {
	if s.LegacyLogs {
		if n, err := strconv.Atoi(strings.TrimPrefix(id, "R")); err == nil && n >= 6 && n <= 10 {
			return fmt.Sprintf("R%02d", n-2)
		}
	}
	return id
}

func (s *deleteState) reset() {
	s.LegacyLogs = false
	s.RunState = RunState{SchemaVersion: StateSchemaVersion, Status: Running, Config: s.Config}
	first := 1
	for i, last := range []int{4, 6, 9, 10} {
		stage := StageState{Number: i + 1, Status: Pending}
		for ; first <= last; first++ {
			stage.Steps = append(stage.Steps, StepState{ID: fmt.Sprintf("R%02d", first), Status: Pending, NodeObservation: "unavailable"})
		}
		s.Stages = append(s.Stages, stage)
	}
}

func (s *deleteState) locked() bool { return s.Stages[1].Status != Pending }

func (s *deleteState) snapshot() any {
	return map[string]any{"id": s.ID, "clusterUID": s.ClusterUID, "node": s.Node, "skipNodeCleanup": s.SkipNodeCleanup,
		"status": s.Status, "stages": s.Stages, "error": s.Error, "locked": s.locked()}
}

type deleteStore struct{ scaleStore }

func (d deleteStore) path(parts ...string) string {
	return filepath.Join(append([]string{d.work, ".ani-web", "delete-node"}, parts...)...)
}

func (d deleteStore) load(id string) (*deleteState, error) {
	if !scaleID.MatchString(id) {
		return nil, fmt.Errorf("invalid delete run")
	}
	raw, err := os.ReadFile(d.path(id, "state.json"))
	if err != nil {
		return nil, err
	}
	var s deleteState
	if json.Unmarshal(raw, &s) != nil || s.ID != id || s.ClusterUID == "" || s.Node == "" || len(s.Stages) != 4 || s.SchemaVersion != StateSchemaVersion {
		return nil, fmt.Errorf("invalid delete state")
	}
	// In the previous eight-step layout R04 was drain, not a storage
	// preflight. Such runs could only start on non-storage workers.
	if len(s.Stages[0].Steps) == 3 && len(s.Stages[1].Steps) == 1 && len(s.Stages[2].Steps) == 3 && len(s.Stages[3].Steps) == 1 {
		s.LegacyLogs = true
		n := 6
		for i := 1; i < len(s.Stages); i++ {
			for j := range s.Stages[i].Steps {
				s.Stages[i].Steps[j].ID = fmt.Sprintf("R%02d", n)
				n++
			}
		}
		s.Stages[0].Steps = append(s.Stages[0].Steps, StepState{ID: "R04", Status: Succeeded, Skipped: true})
		s.Stages[1].Steps = append([]StepState{{ID: "R05", Status: Succeeded, Skipped: true}}, s.Stages[1].Steps...)
	}
	return &s, nil
}

func (d deleteStore) current() (*deleteState, error) {
	raw, err := os.ReadFile(d.path("current.json"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var m runMarker
	if err = json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return d.load(m.ID)
}

func (d deleteStore) save(s *deleteState) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return atomicPrivateFile(d.path(s.ID, "state.json"), b)
}

func (d deleteStore) create(s *deleteState, cfg *Config) error {
	id, err := newID()
	if err != nil {
		return err
	}
	s.ID = id
	s.Config.SHA256 = cfg.SHA256
	s.reset()
	if err = atomicPrivateFile(d.path(id, "request.yaml"), cfg.YAML); err != nil {
		return err
	}
	if err = d.save(s); err != nil {
		return err
	}
	b, err := json.Marshal(runMarker{ID: id})
	if err != nil {
		return err
	}
	return atomicPrivateFile(d.path("current.json"), b)
}

func (d deleteStore) request(s *deleteState) (*Config, error) {
	raw, err := os.ReadFile(d.path(s.ID, "request.yaml"))
	if err != nil {
		return nil, err
	}
	cfg, err := ParseConfig(raw)
	if err != nil || cfg.SHA256 != s.Config.SHA256 {
		return nil, ErrTopologyChanged
	}
	return cfg, nil
}

// Expand ranges in their declared order before dropping the target. Validate
// references here because native role parsing treats a missing host as fatal.
func withoutNode(cfg *Config, target string) (*Config, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(cfg.YAML, &doc); err != nil {
		return nil, err
	}
	spec := mappingField(doc.Content[0], "spec")
	hosts, roles := mappingField(spec, "hosts"), mappingField(spec, "roleGroups")
	if hosts == nil || roles == nil {
		return nil, ErrTopologyChanged
	}
	names := map[string]bool{}
	kept := hosts.Content[:0]
	for _, h := range hosts.Content {
		name := nodeName(h)
		if name == "" || names[name] {
			return nil, ErrTopologyChanged
		}
		names[name] = true
		if name != target {
			kept = append(kept, h)
		}
	}
	if !names[target] {
		return nil, ErrTopologyChanged
	}
	hosts.Content = kept
	ceph := mappingField(mappingField(spec, "storage"), "ceph")
	if nodes := mappingField(ceph, "nodes"); nodes != nil {
		for i, n := range nodes.Content {
			if nodeName(n) == target {
				nodes.Content = append(nodes.Content[:i], nodes.Content[i+1:]...)
				break
			}
		}
	}
	for i := 1; i < len(roles.Content); i += 2 {
		group := roles.Content[i]
		var members []*yaml.Node
		for _, entry := range group.Content {
			name := entry.Value
			if names[name] {
				if name != target {
					members = append(members, entry)
				}
				continue
			}
			match := roleRange.FindStringSubmatch(name)
			if match == nil || !strings.HasSuffix(name, match[0]) {
				return nil, ErrTopologyChanged
			}
			first, e1 := strconv.Atoi(match[1])
			last, e2 := strconv.Atoi(match[2])
			if e1 != nil || e2 != nil || last < first || last-first >= len(names) {
				return nil, ErrTopologyChanged
			}
			prefix := strings.TrimSuffix(name, match[0])
			for offset := 0; offset <= last-first; offset++ {
				member := prefix + strconv.Itoa(first+offset)
				if !names[member] {
					return nil, ErrTopologyChanged
				}
				if member != target {
					members = append(members, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: member})
				}
			}
		}
		group.Content = members
	}
	raw, err := yaml.Marshal(&doc)
	if err != nil {
		return nil, err
	}
	return ParseConfig(raw)
}
