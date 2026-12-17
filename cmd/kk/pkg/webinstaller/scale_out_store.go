package webinstaller

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
)

type scaleStore struct{ work string }

func (d scaleStore) path(parts ...string) string {
	return filepath.Join(append([]string{d.work, ".ani-web", "scale-out"}, parts...)...)
}

type scaleDiff struct {
	HasNewMaster bool     `json:"hasNewMaster"`
	HasNewEtcd   bool     `json:"hasNewEtcd"`
	Existing     int      `json:"existing"`
	Added        []string `json:"added"`
	Disks        int      `json:"disks"`
}

type scaleState struct {
	RunState
	ID           string                `json:"id"`
	ClusterUID   string                `json:"clusterUID"`
	FSID         string                `json:"fsid,omitempty"`
	OriginalCeph []api.CephStorageNode `json:"originalCeph,omitempty"`
	Diff         scaleDiff             `json:"diff"`
	FromDraft    bool                  `json:"fromDraft"`
	BaselineHash string                `json:"baselineHash"`
}

func (s *scaleState) reset() {
	s.RunState.Status = Running
	s.SchemaVersion = StateSchemaVersion
	s.Error = nil
	s.Resume = ResumeState{}
	s.Stages = nil
	first := 1
	for i, last := range []int{1, 5, 13, 25, 32} {
		st := StageState{Number: i + 1, Status: Pending}
		for ; first <= last; first++ {
			st.Steps = append(st.Steps, StepState{ID: fmt.Sprintf("A%02d", first), Status: Pending, NodeObservation: "unavailable"})
		}
		s.Stages = append(s.Stages, st)
	}
}

func (s *scaleState) locked() bool { return s.Stages[2].Status != Pending }

// Never serialize the persisted config lock, paths or credentials to the client.
func (s *scaleState) snapshot() any {
	return map[string]any{"id": s.ID, "status": s.Status, "stages": s.Stages, "error": s.Error,
		"clusterUID": s.ClusterUID, "diff": s.Diff, "locked": s.locked()}
}

var scaleID = regexp.MustCompile("^[a-f0-9]{32}$")

func (d scaleStore) load(id string) (*scaleState, error) {
	if !scaleID.MatchString(id) {
		return nil, fmt.Errorf("invalid scale-out run")
	}
	b, err := os.ReadFile(d.path(id, "state.json"))
	if err != nil {
		return nil, err
	}
	var s scaleState
	if json.Unmarshal(b, &s) != nil || s.ID != id || len(s.Stages) != 5 || s.ClusterUID == "" || s.SchemaVersion != StateSchemaVersion {
		return nil, fmt.Errorf("invalid scale-out state")
	}
	return &s, nil
}
func (d scaleStore) current() (*scaleState, error) {
	b, err := os.ReadFile(d.path("current.json"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var marker runMarker
	if json.Unmarshal(b, &marker) != nil {
		return nil, fmt.Errorf("invalid scale-out run marker")
	}
	return d.load(marker.ID)
}
func (d scaleStore) save(s *scaleState) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return atomicPrivateFile(d.path(s.ID, "state.json"), b)
}
func (d scaleStore) create(s *scaleState, cfg *Config) error {
	id, err := newID()
	if err != nil {
		return err
	}
	s.ID = id
	s.reset()
	s.Config.SHA256 = cfg.SHA256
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
func (d scaleStore) request(s *scaleState) (*Config, error) {
	raw, err := os.ReadFile(d.path(s.ID, "request.yaml"))
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != s.Config.SHA256 {
		return nil, ErrTopologyChanged
	}
	return ParseConfig(raw)
}

func (d scaleStore) baseline() (*Config, bool, error) {
	draft, err := readDraft(d.work)
	if err == nil {
		cfg, e := ParseConfig([]byte(draft.YAML))
		return cfg, true, e
	}
	if !os.IsNotExist(err) {
		return nil, false, err
	}
	raw, err := os.ReadFile(d.path("baseline.yaml"))
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	cfg, err := ParseConfig(raw)
	return cfg, false, err
}

func (d scaleStore) commit(s *scaleState, cfg *Config) error {
	if !s.FromDraft {
		return atomicPrivateFile(d.path("baseline.yaml"), cfg.YAML)
	}
	path := filepath.Join(d.work, ".ani-web", "draft.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	fields["yaml"], err = json.Marshal(string(cfg.YAML))
	if err != nil {
		return err
	}
	b, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	return atomicPrivateFile(path, b)
}
