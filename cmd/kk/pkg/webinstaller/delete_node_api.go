package webinstaller

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/plugins/storage"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
)

type deleteNodeController struct {
	deleteStore
	server *Server
	active string
	cancel context.CancelFunc
	events *eventBuffer
}

func newDeleteNodeController(s *Server) *deleteNodeController {
	a := &deleteNodeController{deleteStore: deleteStore{s.scale.scaleStore}, server: s}
	if last, err := a.current(); err == nil && last != nil && last.Status == Running {
		if lock, e := AcquireWorkLock(a.work); e == nil {
			defer lock.Close()
			last.Interrupt()
			_ = a.save(last)
		}
	}
	return a
}

func (a *deleteNodeController) routes(m *http.ServeMux) {
	m.HandleFunc("POST /api/v1/delete-node/validate", a.submit)
	m.HandleFunc("POST /api/v1/delete-node/runs", a.submit)
	m.HandleFunc("GET /api/v1/delete-node/runs/{id}", a.get)
	m.HandleFunc("POST /api/v1/delete-node/runs/{id}/resume", a.submit)
	m.HandleFunc("POST /api/v1/delete-node/runs/{id}/stop", a.stop)
	m.HandleFunc("GET /api/v1/delete-node/runs/{id}/events", a.stream)
	m.HandleFunc("GET /api/v1/delete-node/runs/{id}/steps/{step}/logs", a.logs)
}

func (a *deleteNodeController) blocked(w http.ResponseWriter) bool {
	s, err := a.current()
	if err != nil {
		writeError(w, 500, "state_unavailable")
		return true
	}
	if s != nil && s.Status != Succeeded && (s.Status == Running || s.locked()) {
		writeError(w, 409, "delete_locked")
		return true
	}
	return false
}

func (a *deleteNodeController) scaleBlocked(w http.ResponseWriter) bool {
	s, err := a.server.scale.current()
	if err != nil {
		writeError(w, 500, "state_unavailable")
		return true
	}
	if s != nil && s.Status != Succeeded && (s.Status == Running || s.locked()) {
		writeError(w, 409, "scale_locked")
		return true
	}
	return false
}

func (a *deleteNodeController) guardInstall(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.blocked(w) && !a.scaleBlocked(w) {
			next(w, r)
		}
	}
}

func workloadPods(ctx context.Context, c *scaleCluster, node string) (int, error) {
	pods, err := c.client.CoreV1().Pods("").List(ctx, metav1.ListOptions{FieldSelector: fields.OneTermEqualSelector("spec.nodeName", node).String()})
	if err != nil {
		return 0, err
	}
	count := 0
	for _, p := range pods.Items {
		if p.Spec.NodeName != node || p.Status.Phase == corev1.PodSucceeded || p.Status.Phase == corev1.PodFailed {
			continue
		}
		if _, mirror := p.Annotations[corev1.MirrorPodAnnotationKey]; mirror {
			continue
		}
		if src := p.Annotations["kubernetes.io/config.source"]; src == "file" || src == "http" {
			continue
		}
		daemon := false
		for _, owner := range p.OwnerReferences {
			if owner.Kind == "DaemonSet" {
				daemon = true
				break
			}
		}
		if !daemon {
			count++
		}
	}
	return count, nil
}

// Resolve the first Master in KubeKey role order, without initializing a
// runtime or touching its global logger during the read-only preview.
func previewCephRemoval(ctx context.Context, cfg *Config, s *deleteState, c *scaleCluster) string {
	if !c.Ceph.Enabled {
		s.CephRemovalInfo = storage.CephRemovalInfo{}
		return ""
	}
	spec := &cfg.Cluster.Spec
	members := spec.RoleGroups["master"]
	if len(members) == 0 {
		members = spec.RoleGroups["control-plane"]
	}
	if len(members) == 0 {
		return "delete_inventory"
	}
	first := members[0]
	if match := roleRange.FindStringSubmatch(first); match != nil {
		n, _ := strconv.Atoi(match[1])
		first = strings.TrimSuffix(first, match[0]) + strconv.Itoa(n)
	}
	for _, h := range api.SetDefaultHostsCfg(spec) {
		if h.Name != first {
			continue
		}
		r, closeProbe, err := connectProbe(ctx, h)
		if err != nil {
			return "delete_ceph_unhealthy"
		}
		defer closeProbe()
		info, err := storage.CheckCephRemoval(ctx, r, s.Node, cephPaths(spec.Storage.Ceph.Nodes, s.Node))
		if err != nil {
			code := storage.CephRemovalErrorCode(err)
			if code == "delete_ceph_automatic" {
				return "delete_ceph_in_use"
			}
			return code
		}
		if info.CephFSID != c.Ceph.FSID {
			return "delete_ceph_unhealthy"
		}
		s.CephRemovalInfo = info
		return ""
	}
	return "delete_inventory"
}

func (a *deleteNodeController) submit(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req deleteRequest
	if id == "" {
		if decodeScale(r, &req) != nil || req.Node == "" || req.ClusterUID == "" {
			writeError(w, 400, "invalid_config")
			return
		}
	} else if !emptyResume(w, r, "delete_locked") {
		return
	}

	lock, err := AcquireWorkLock(a.work)
	if err != nil {
		writeError(w, 409, "workdir_locked")
		return
	}
	started := false
	defer func() {
		if !started {
			lock.Close()
		}
	}()
	srv := a.server
	srv.mu.Lock()
	busy := srv.ctx.Err() != nil || srv.cancelInstall != nil || srv.scale.active != "" || a.active != ""
	srv.mu.Unlock()
	if busy {
		writeError(w, 409, "workdir_locked")
		return
	}
	if a.scaleBlocked(w) || (id == "" && a.blocked(w)) {
		return
	}

	base, draft, err := a.baseline()
	if err != nil || base == nil {
		writeError(w, 400, "delete_baseline")
		return
	}
	cfg := base
	s := &deleteState{deleteRequest: req, FromDraft: draft}
	if id != "" {
		s, err = a.current()
		if err != nil || s == nil || s.ID != id || s.Status != Failed || s.FromDraft != draft {
			writeError(w, 409, "delete_resume")
			return
		}
		cfg, err = a.request(s)
		if err != nil {
			writeError(w, 409, "delete_resume")
			return
		}
	}
	c, err := a.observe(r.Context(), cfg)
	if err != nil || c.UID != s.ClusterUID {
		writeError(w, 409, "delete_identity")
		return
	}
	installed, err := ReadState(a.work)
	if installed != nil && installed.Status == Running {
		writeError(w, 409, "workdir_locked")
		return
	}
	if err != nil || installed != nil && installed.Config.ClusterUID != "" && installed.Config.ClusterUID != s.ClusterUID {
		writeError(w, 409, "delete_identity")
		return
	}
	after, err := withoutNode(cfg, s.Node)
	if err != nil {
		writeError(w, 409, "delete_inventory")
		return
	}
	locked := id != "" && s.locked()
	node, remaining, code := s.check(c, cfg, after, locked)
	if code != "" {
		writeError(w, 409, code)
		return
	}
	// A crash can occur between replacing the baseline and persisting R10.
	committed := base.SHA256 != cfg.SHA256
	if committed && (!locked || node != nil || base.SHA256 != after.SHA256 || !s.completedSteps()["R09"]) {
		writeError(w, 409, "delete_resume")
		return
	}
	if !locked {
		if code := previewCephRemoval(r.Context(), cfg, s, c); code != "" {
			writeError(w, 409, code)
			return
		}
	}
	if r.URL.Path == "/api/v1/delete-node/validate" {
		pods, e := workloadPods(r.Context(), c, s.Node)
		if e != nil {
			writeError(w, 409, "delete_pods")
			return
		}
		writeJSON(w, 200, map[string]any{"node": s.Node, "address": node.Address, "ip": node.IP, "roles": node.Roles, "gpu": node.GPU,
			"hasCeph": s.HasCeph, "cephDevices": s.CephDevices, "cephMigrateBytes": s.CephMigrateBytes,
			"remainingCephNodes": s.RemainingCephNodes, "cephMinNodes": s.CephMinNodes,
			"workloadPods": pods, "remainingWorkers": remaining, "skipNodeCleanup": s.SkipNodeCleanup})
		return
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.ctx.Err() != nil || srv.cancelInstall != nil {
		writeError(w, 409, "workdir_locked")
		return
	}
	if id == "" {
		s.NodeUID = node.uid
		err = a.create(s, cfg)
	} else {
		if !locked {
			s.reset()
		}
		s.Status, s.Error, s.Resume = Running, nil, ResumeState{}
		err = a.save(s)
	}
	if err != nil {
		writeError(w, 500, "state_unavailable")
		return
	}
	ctx, cancel := context.WithCancel(srv.ctx)
	a.active, a.cancel, a.events = s.ID, cancel, newEventBuffer(1024)
	j := deleteJob{deleteStore: a.deleteStore, state: s, cfg: cfg, after: after, events: a.events, removed: node == nil || s.completedSteps()["R06"], committed: committed}
	srv.tasks.Add(1)
	started = true
	go func() {
		defer srv.tasks.Done()
		defer lock.Close()
		defer cancel()
		if err := j.run(ctx); err != nil {
			fmt.Fprintf(srv.opts.Output, "删除任务 %s 未完成，请查看步骤日志\n", s.ID)
		}
		srv.mu.Lock()
		a.active, a.cancel = "", nil
		srv.mu.Unlock()
	}()
	writeJSON(w, 202, map[string]string{"id": s.ID})
}

func (a *deleteNodeController) get(w http.ResponseWriter, r *http.Request) {
	s, err := a.load(r.PathValue("id"))
	if err != nil {
		writeError(w, 404, "run_not_found")
		return
	}
	writeJSON(w, 200, s.snapshot())
}

func (a *deleteNodeController) stop(w http.ResponseWriter, r *http.Request) {
	a.server.mu.Lock()
	defer a.server.mu.Unlock()
	if a.cancel == nil || a.active != r.PathValue("id") {
		writeError(w, 409, "delete_inactive")
		return
	}
	a.cancel()
	writeJSON(w, 202, map[string]string{"id": a.active})
}

func (a *deleteNodeController) logs(w http.ResponseWriter, r *http.Request) {
	s, err := a.load(r.PathValue("id"))
	if err != nil {
		writeError(w, 404, "run_not_found")
		return
	}
	// Preserve the filenames and offsets of a pre-Ceph run across resume.
	if s.LegacyLogs {
		id := r.PathValue("step")
		stage := s.stepStage(id)
		if _, step, err := s.findStep(stage, id); err == nil && s.logStep(id) != id {
			step.ID = s.logStep(id)
			r.SetPathValue("step", step.ID)
			s.Stages = make([]StageState, stage)
			s.Stages[stage-1] = StageState{Number: stage, Steps: []StepState{*step}}
		}
	}
	serveOperationLogs(w, r, &s.RunState, a.path(s.ID, "logs"))
}

func (a *deleteNodeController) stream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := a.load(id); err != nil {
		writeError(w, 404, "run_not_found")
		return
	}
	a.server.mu.Lock()
	var b *eventBuffer
	if a.active == id {
		b = a.events
	}
	a.server.mu.Unlock()
	serveOperationEvents(w, r, a.server.ctx, b, func() (any, Status, error) {
		s, err := a.load(id)
		if err != nil {
			return nil, "", err
		}
		return s.snapshot(), s.Status, nil
	})
}
