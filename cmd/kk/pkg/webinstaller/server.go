package webinstaller

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/config/templates"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/version/kubernetes"
	"gopkg.in/yaml.v3"
)

type ServerOptions struct {
	WorkDir string
	Output  io.Writer
}
type Server struct {
	scale         *scaleOutController
	deletion      *deleteNodeController
	opts          ServerOptions
	probeMu       sync.Mutex
	mu            sync.Mutex
	runID         string
	events        *eventBuffer
	ctx           context.Context
	cancel        context.CancelFunc
	cancelInstall context.CancelFunc
	stopping      bool
	tasks         sync.WaitGroup
	install       func(context.Context, installRequest, func(installUpdate)) error
	redact        *redactor
}

func NewServer(opts ServerOptions) (*Server, error) {
	work, err := filepath.Abs(opts.WorkDir)
	if err != nil {
		return nil, fmt.Errorf("invalid_workdir")
	}
	opts.WorkDir = work
	if filepath.Base(work) != api.DefaultPreDir {
		return nil, fmt.Errorf("workdir_must_be_ani_installer")
	}
	ctx, cancel := context.WithCancel(context.Background())
	if opts.Output == nil {
		opts.Output = io.Discard
	}
	s := &Server{ctx: ctx, cancel: cancel, install: runInstallation, opts: opts, events: newEventBuffer(1024)}
	var marker runMarker
	if b, err := os.ReadFile(filepath.Join(work, ".ani-web", "run.json")); err == nil && json.Unmarshal(b, &marker) == nil {
		s.runID = marker.ID
		if lock, err := AcquireWorkLock(work); err == nil {
			s.reconcileRun(marker.ID)
			lock.Close()
		} else {
			cancel()
			return nil, err
		}
	}
	s.scale = newScaleOutController(s)
	s.deletion = newDeleteNodeController(s)
	return s, nil
}

// Caller holds the work lock and has exclusive access to the run.
func (s *Server) reconcileRun(id string) {
	markerPath := filepath.Join(s.opts.WorkDir, ".ani-web", "run.json")
	raw, err := os.ReadFile(markerPath)
	var marker runMarker
	if err != nil || json.Unmarshal(raw, &marker) != nil || marker.ID != id {
		return
	}
	store, err := OpenStore(s.opts.WorkDir)
	if err != nil {
		return
	}
	state, err := store.Snapshot()
	if err != nil {
		return
	}
	if state == nil {
		if os.Remove(markerPath) == nil {
			s.runID = ""
		}
	} else if state.Error != nil && state.Error.Code == "interrupted" {
		s.events.publish("error", map[string]string{"error": "interrupted"})
	}
}

func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
func yamlField(node *yaml.Node, key string) *yaml.Node {
	if n := mappingField(node, key); n != nil {
		return n
	}
	value := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
	return value
}

func defaultDraft() (Draft, error) {
	raw, err := templates.GenerateCluster(&templates.Options{Name: "ani", KubeVersion: api.DefaultKubeVersion, ContainerManager: "containerd"})
	if err != nil {
		return Draft{}, err
	}
	var doc yaml.Node
	if err = yaml.Unmarshal([]byte(raw), &doc); err != nil {
		return Draft{}, err
	}
	spec := yamlField(doc.Content[0], "spec")
	network := yamlField(spec, "network")
	kcn := yamlField(network, "kcn")
	registry := yamlField(spec, "registry")
	defaults := []struct {
		node  *yaml.Node
		key   string
		value any
	}{
		{spec, "hosts", []any{}},
		{spec, "roleGroups", map[string][]string{"etcd": {}, "control-plane": {}, "worker": {}, "registry": {}}},
		{yamlField(spec, "controlPlaneEndpoint"), "internalLoadbalancer", api.Haproxy},
		{yamlField(yamlField(spec, "storage"), "ceph"), "nodes", []any{}},
		{kcn, "managementInterface", ""},
		{kcn, "encapNetworks", []string{}},
		{kcn, "intranetNetworks", []string{yamlField(network, "kubePodsCIDR").Value, yamlField(network, "kubeServiceCIDR").Value}},
		{yamlField(spec, "dns"), "dnsEtcHosts", ""},
		{registry, "auths", map[string]map[string]string{
			yamlField(registry, "privateRegistry").Value: {"username": "admin", "password": "Harbor12345"},
		}},
	}
	for _, entry := range defaults {
		if err := yamlField(entry.node, entry.key).Encode(entry.value); err != nil {
			return Draft{}, fmt.Errorf("encode default %s: %w", entry.key, err)
		}
	}
	var out bytes.Buffer
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err = encoder.Encode(&doc); err != nil {
		return Draft{}, err
	}
	if err = encoder.Close(); err != nil {
		return Draft{}, err
	}
	return Draft{configForm: configForm{YAML: out.String()}}, nil
}
func (s *Server) draft() (Draft, error) {
	d, err := readDraft(s.opts.WorkDir)
	if err == nil && s.runID != "" {
		// Resume the installation with the options it originally used.
		return d, nil
	}
	if os.IsNotExist(err) {
		d, err = defaultDraft()
	}
	d.StorageMode = "ceph"
	d.InitializeRegistry = true
	return d, err
}
func (s *Server) hasRun(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return id != "" && s.runID == id
}
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/bootstrap", s.bootstrap)
	mux.HandleFunc("GET /api/v1/config", s.getConfig)
	mux.HandleFunc("PUT /api/v1/config", s.deletion.guardInstall(s.putConfig))
	mux.HandleFunc("POST /api/v1/config/validate", s.validateConfig)
	mux.HandleFunc("POST /api/v1/runs", s.deletion.guardInstall(s.startRun))
	mux.HandleFunc("GET /api/v1/runs/{id}", s.getRun)
	mux.HandleFunc("POST /api/v1/runs/{id}/resume", s.deletion.guardInstall(s.resumeRun))
	mux.HandleFunc("POST /api/v1/runs/{id}/steps/{step}/retry", s.deletion.guardInstall(s.retryStep))
	mux.HandleFunc("POST /api/v1/runs/{id}/stop", s.stopRun)
	mux.HandleFunc("GET /api/v1/runs/{id}/steps/{step}/logs", s.getLogs)
	mux.HandleFunc("GET /api/v1/runs/{id}/events", func(w http.ResponseWriter, r *http.Request) { s.serveEvents(w, r, r.PathValue("id")) })
	mux.HandleFunc("GET /api/v1/files", s.listFiles)
	mux.HandleFunc("POST /api/v1/nodes/parse", parseNodeAddresses)
	mux.HandleFunc("POST /api/v1/storage/disks", s.probeHosts(storageDisks))
	mux.HandleFunc("POST /api/v1/network/interfaces", s.probeHosts(networkInterfaces))
	s.scale.routes(mux)
	s.deletion.routes(mux)
	if ui, err := uiHandler(); err == nil {
		mux.Handle("GET /", ui)
	}
	return mux
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}
func decodeJSON(r *http.Request, v any) error {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20)).Decode(v)
}
func (s *Server) bootstrap(w http.ResponseWriter, r *http.Request) {
	d, err := defaultDraft()
	if err != nil {
		writeError(w, 500, "bootstrap_unavailable")
		return
	}
	yaml, err := scrubYAML(d.YAML)
	if err != nil {
		writeError(w, 500, "bootstrap_unavailable")
		return
	}
	writeJSON(w, 200, map[string]any{
		"yaml": yaml, "versions": kubernetes.SupportedK8sVersionList(), "workDir": s.opts.WorkDir,
		"installDir": filepath.Dir(s.opts.WorkDir), "runID": s.currentRunID(), "offline": true,
		"defaults": map[string]any{
			"spec.controlPlaneEndpoint.domain":       api.DefaultLBDomain,
			"spec.controlPlaneEndpoint.port":         api.DefaultLBPort,
			"spec.controlPlaneEndpoint.kubevip.mode": api.DefaultKubeVipMode,
			"spec.kubernetes.version":                api.DefaultKubeVersion,
			"spec.kubernetes.clusterName":            api.DefaultClusterName,
			"spec.kubernetes.dnsDomain":              api.DefaultDNSDomain,
			"spec.kubernetes.proxyMode":              api.DefaultProxyMode,
			"spec.kubernetes.maxPods":                api.DefaultMaxPods,
			"spec.kubernetes.podPidsLimit":           api.DefaultPodPidsLimit,
			"spec.kubernetes.nodeCidrMaskSize":       api.DefaultNodeCidrMaskSize,
			"spec.kubernetes.nodeCidrMaskSizeIPv6":   api.DefaultNodeCidrMaskSizeIPv6,
			"spec.etcd.type":                         api.KubeKey,
			"spec.etcd.backupDir":                    api.DefaultEtcdBackupDir,
			"spec.etcd.backupScript":                 api.DefaultEtcdBackupScriptDir,
			"spec.etcd.backupPeriod":                 api.DefaultEtcdBackupPeriod,
			"spec.etcd.keepBackupNumber":             api.DefaultKeepBackNumber,
			"spec.system.timezone":                   api.DefaultTimezone,
		},
	})
}
func (s *Server) snapshotEvent(id string) any {
	state, _ := ReadState(s.opts.WorkDir)
	state = s.safeState(state)
	offsets := map[string]int64{}
	if state != nil {
		for _, stage := range state.Stages {
			for _, step := range stage.Steps {
				if st, err := os.Stat(s.stepPath(stage.Number, step.ID)); err == nil {
					offsets[step.ID] = st.Size()
				}
			}
		}
	}
	return map[string]any{"id": id, "state": state, "logOffsets": offsets}
}
func (s *Server) onInstallUpdate(m installUpdate) {
	if m.Event != nil {
		e := *m.Event
		s.mu.Lock()
		redact := s.redact
		s.mu.Unlock()
		if e.Step != "" {
			if redact != nil {
				e.Step = redact.line(e.Step)
			} else {
				e.Step = "[REDACTED]"
			}
		}
		switch e.Status {
		case "", "Pending", "Running", "Succeeded", "Failed":
		default:
			e.Status = ""
		}
		if e.Step != "" && m.Event.Status == "" {
			fmt.Fprintln(s.opts.Output, e.Line)
			s.events.publish("log", e)
		} else if e.Step != "" {
			kind := "module.finished"
			if e.Status == "Running" {
				kind = "module.started"
			}
			fmt.Fprintf(s.opts.Output, "[Stage %d] %s %s\n", e.Stage, e.Step, e.Status)
			s.events.publish(kind, e)
		} else {
			fmt.Fprintf(s.opts.Output, "[Stage %d] %s\n", e.Stage, e.Status)
			s.events.publish("snapshot", s.snapshotEvent(s.currentRunID()))
		}
	}
	if m.Result != nil {
		for node, status := range m.Result.Nodes {
			step := m.Result.ID
			s.mu.Lock()
			redact := s.redact
			s.mu.Unlock()
			if redact != nil {
				step = redact.line(step)
				node = redact.line(node)
				status = redact.line(status)
			} else {
				step = "[REDACTED]"
				node = "[REDACTED]"
				status = "[REDACTED]"
			}
			s.events.publish("node.result", map[string]string{"step": step, "node": node, "status": status})
		}
	}
}
func (s *Server) currentRunID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runID != "" {
		if s.cancelInstall == nil {
			if _, err := os.Stat(filepath.Join(s.opts.WorkDir, ".ani-web", "state.json")); os.IsNotExist(err) {
				return ""
			}
		}
	}
	return s.runID
}
