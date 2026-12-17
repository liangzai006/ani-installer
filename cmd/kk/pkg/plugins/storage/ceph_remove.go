package storage

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/cache"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/logger"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/task"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/validation"
)

const (
	removeCtl   = "/usr/local/bin/kubectl --kubeconfig=/etc/kubernetes/admin.conf --request-timeout=15s -n rook-ceph "
	removeTools = "exec deploy/rook-ceph-tools -- ceph "
	removalKey  = "cephRemoval"
)

// CephRemovalInfo binds cleanup to the inventory seen before the CR is patched.
type CephRemovalInfo struct {
	HasCeph            bool     `json:"hasCeph"`
	CephFSID           string   `json:"cephFSID,omitempty"`
	CephDevices        []string `json:"cephDevices,omitempty"`
	CephOSDs           []int    `json:"cephOSDs,omitempty"`
	CephMigrateBytes   uint64   `json:"cephMigrateBytes,omitempty"`
	RemainingCephNodes int      `json:"remainingCephNodes,omitempty"`
	CephMinNodes       int      `json:"cephMinNodes,omitempty"`
}

func (i CephRemovalInfo) Cache(c *cache.Cache) { c.Set(removalKey, i) }

type removalError struct{ code, reason string }

func (e *removalError) Error() string { return e.code + ": " + e.reason }

func CephRemovalErrorCode(err error) string {
	var e *removalError
	if errors.As(err, &e) {
		return e.code
	}
	return "delete_ceph_unhealthy"
}

type removalClient struct {
	ctx    context.Context
	runner *connector.Runner
	target string
}

func (c removalClient) cmd(args string) (string, error) {
	if err := c.ctx.Err(); err != nil {
		return "", err
	}
	return c.runner.SudoCmd(removeCtl+args, false)
}

func (c removalClient) read(args string, dst any) error {
	out, err := c.cmd(args)
	if err != nil {
		return err
	}
	if err = json.Unmarshal([]byte(out), dst); err != nil {
		return fmt.Errorf("invalid response to %s: %w", args, err)
	}
	return nil
}

type removalCluster struct {
	Metadata struct{ ResourceVersion string }
	Status   struct {
		Phase string
		Ceph  struct{ FSID string }
	}
	Spec struct {
		Storage struct {
			UseAllNodes, UseAllDevices bool
			Nodes                      []json.RawMessage
		}
	}
	remaining []json.RawMessage
	devices   []string
	declared  bool
}

func (c removalClient) cluster() (*removalCluster, error) {
	out, err := c.cmd("get cephcluster rook-ceph --ignore-not-found -o json 2>&1")
	if err != nil {
		// --ignore-not-found handles a missing CR, but not a missing CRD.
		if strings.Contains(out, "doesn't have a resource type") && strings.Contains(out, "cephcluster") {
			return nil, nil
		}
		return nil, err
	}
	if strings.TrimSpace(out) == "" {
		return nil, nil
	}
	var cr removalCluster
	if err = json.Unmarshal([]byte(out), &cr); err != nil {
		return nil, err
	}
	st := cr.Spec.Storage
	automatic := st.UseAllNodes || st.UseAllDevices
	seen := map[string]bool{}
	for _, raw := range st.Nodes {
		var n struct {
			Name          string
			UseAllDevices bool
			Devices       []struct{ Name string }
		}
		if err = json.Unmarshal(raw, &n); err != nil {
			return nil, err
		}
		if n.Name == "" || seen[n.Name] {
			return nil, fmt.Errorf("invalid Ceph storage node %q", n.Name)
		}
		seen[n.Name] = true
		automatic = automatic || n.UseAllDevices
		if n.Name != c.target {
			cr.remaining = append(cr.remaining, raw)
			continue
		}
		cr.declared = true
		for _, d := range n.Devices {
			cr.devices = append(cr.devices, d.Name)
		}
	}
	if automatic {
		return nil, &removalError{"delete_ceph_automatic", "automatic storage discovery is enabled"}
	}
	cr.Status.Ceph.FSID = strings.ToLower(cr.Status.Ceph.FSID)
	return &cr, nil
}

func (c removalClient) checkMon() error {
	var pods corev1.PodList
	if err := c.read("get pods -l app=rook-ceph-mon -o json", &pods); err != nil {
		return err
	}
	for _, p := range pods.Items {
		if p.Spec.NodeName == c.target && p.DeletionTimestamp == nil && p.Status.Phase != corev1.PodSucceeded && p.Status.Phase != corev1.PodFailed {
			return &removalError{"delete_ceph_mon", "target hosts a Ceph MON"}
		}
	}
	return nil
}

// Use the union of CRUSH and Rook placement. Never purge an ID claimed by
// both the target and another host (for example after rescheduling).
func (c removalClient) discover() ([]int, bool, error) {
	var tree struct {
		Nodes []struct {
			Name, Type string
			Children   []int
		}
	}
	if err := c.read(removeTools+"osd tree -f json", &tree); err != nil {
		return nil, false, err
	}
	if tree.Nodes == nil {
		return nil, false, fmt.Errorf("missing CRUSH tree")
	}
	var deployments appsv1.DeploymentList
	var pods corev1.PodList
	if err := c.read("get deploy -l app=rook-ceph-osd -o json", &deployments); err != nil {
		return nil, false, err
	}
	if err := c.read("get pods -l app=rook-ceph-osd -o json", &pods); err != nil {
		return nil, false, err
	}
	hosts := map[int]string{}
	bucket := false
	add := func(id int, host string) error {
		if id < 0 || host == "" {
			return fmt.Errorf("invalid OSD placement")
		}
		if other := hosts[id]; other != "" && other != host && (host == c.target || other == c.target) {
			return fmt.Errorf("conflicting host for osd.%d", id)
		}
		hosts[id] = host
		return nil
	}
	for _, n := range tree.Nodes {
		if n.Type != "host" {
			continue
		}
		if n.Name == c.target {
			bucket = true
		}
		for _, id := range n.Children {
			if err := add(id, n.Name); err != nil {
				return nil, false, err
			}
		}
	}
	placement := func(host, label string) error {
		if host == "" {
			return nil
		}
		id, err := strconv.Atoi(label)
		if err != nil || strconv.Itoa(id) != label {
			if host != c.target {
				return nil
			}
			return fmt.Errorf("invalid ceph-osd-id on %s", host)
		}
		return add(id, host)
	}
	for _, d := range deployments.Items {
		label := d.Labels["ceph-osd-id"]
		if label == "" {
			label = d.Spec.Template.Labels["ceph-osd-id"]
		}
		if err := placement(d.Spec.Template.Spec.NodeSelector[corev1.LabelHostname], label); err != nil {
			return nil, false, err
		}
	}
	for _, p := range pods.Items {
		if p.Status.Phase == corev1.PodSucceeded || p.Status.Phase == corev1.PodFailed {
			continue
		}
		if err := placement(p.Spec.NodeName, p.Labels["ceph-osd-id"]); err != nil {
			return nil, false, err
		}
	}
	var ids []int
	for id, host := range hosts {
		if host == c.target {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids, bucket, nil
}

type removalStatus struct {
	FSID   string
	Health struct{ Status string }
	PGMap  struct {
		Total     int    `json:"num_pgs"`
		Misplaced uint64 `json:"misplaced_objects"`
		Degraded  uint64 `json:"degraded_objects"`
		States    []struct {
			State string `json:"state_name"`
			Count int
		} `json:"pgs_by_state"`
	}
}

func (c removalClient) status(fsid string) (removalStatus, error) {
	var s removalStatus
	if err := c.read(removeTools+"status -f json", &s); err != nil {
		return s, err
	}
	if !strings.EqualFold(s.FSID, fsid) || (s.Health.Status != "HEALTH_OK" && s.Health.Status != "HEALTH_WARN") || s.PGMap.States == nil {
		return s, &removalError{"delete_ceph_unhealthy", "cluster FSID, health or PG status is unsafe"}
	}
	return s, nil
}

func (s removalStatus) checkPGs(allOut bool) error {
	count := 0
	for _, pg := range s.PGMap.States {
		count += pg.Count
		parts := strings.Split(pg.State, "+")
		if !slices.Contains(parts, "active") || (!allOut && !slices.Contains(parts, "clean")) {
			return &removalError{"delete_ceph_unhealthy", "unsafe PG state " + pg.State}
		}
		for _, p := range parts {
			switch p {
			case "active", "clean", "scrubbing", "deep", "snaptrim", "snaptrim_wait":
			case "remapped", "backfilling", "backfill_wait", "recovering", "recovery_wait", "misplaced":
				if !allOut {
					return &removalError{"delete_ceph_unhealthy", "unsafe PG state " + pg.State}
				}
			default:
				return &removalError{"delete_ceph_unhealthy", "unsafe PG state " + pg.State}
			}
		}
	}
	if count != s.PGMap.Total {
		return &removalError{"delete_ceph_unhealthy", "incomplete PG status"}
	}
	return nil
}

type removalOSD struct{ OSD, In, Up int }
type removalPlan struct {
	CephRemovalInfo
	osds             map[int]removalOSD
	bucket, declared bool
}

func (c removalClient) capacity(plan *removalPlan) error {
	var df struct {
		Nodes []struct {
			ID   int
			KB   uint64
			Used *uint64 `json:"kb_used"`
		}
	}
	if err := c.read(removeTools+"osd df -f json", &df); err != nil {
		return &removalError{"delete_ceph_capacity", "cannot read OSD capacity"}
	}
	var totalKB, totalUsedKB, targetKB, targetUsedKB uint64
	seen := map[int]bool{}
	for _, n := range df.Nodes {
		if n.ID < 0 {
			continue
		}
		if n.Used == nil || seen[n.ID] {
			return &removalError{"delete_ceph_capacity", "incomplete OSD capacity data"}
		}
		seen[n.ID] = true
		totalKB += n.KB
		totalUsedKB += *n.Used
		if slices.Contains(plan.CephOSDs, n.ID) {
			targetKB += n.KB
			targetUsedKB += *n.Used
		}
	}
	for id := range plan.osds {
		if !seen[id] {
			return &removalError{"delete_ceph_capacity", fmt.Sprintf("missing capacity for osd.%d", id)}
		}
	}
	remainingKB := totalKB - targetKB
	// Compare to ceil(4 * remainingKB / 5) without overflowing byte counters.
	if remainingKB == 0 || totalUsedKB >= remainingKB-remainingKB/5 {
		return &removalError{"delete_ceph_capacity", "projected utilization is at least 80% or no capacity remains"}
	}
	plan.CephMigrateBytes = targetUsedKB * 1024
	return nil
}

func validRemovalFSID(fsid string) bool {
	return cephFSIDPattern.MatchString(fsid) && fsid != "00000000-0000-0000-0000-000000000000"
}

// CheckCephRemoval is read-only. Web preview and both native modules use the
// same master-side discovery, capacity calculation and health checks.
func CheckCephRemoval(ctx context.Context, runner *connector.Runner, target string, declared []string) (CephRemovalInfo, error) {
	p, err := (removalClient{ctx, runner, target}).plan(declared)
	return p.CephRemovalInfo, err
}

func (c removalClient) plan(declared []string) (removalPlan, error) {
	var p removalPlan
	if len(validation.IsDNS1123Subdomain(c.target)) != 0 {
		return p, fmt.Errorf("invalid Ceph removal target")
	}
	cr, err := c.cluster()
	if err != nil || cr == nil {
		return p, err
	}
	if err = c.checkMon(); err != nil {
		return p, err
	}
	p.CephFSID = cr.Status.Ceph.FSID
	p.CephOSDs, p.bucket, err = c.discover()
	if err != nil {
		return p, err
	}
	p.declared = cr.declared
	if !p.declared && len(p.CephOSDs) == 0 {
		return p, nil
	}
	if cr.Status.Phase != "Ready" || !validRemovalFSID(p.CephFSID) {
		return p, &removalError{"delete_ceph_unhealthy", "CephCluster is not Ready or has an invalid FSID"}
	}
	var tools appsv1.Deployment
	if err = c.read("get deploy rook-ceph-tools -o json", &tools); err != nil {
		return p, err
	}
	if tools.Status.ReadyReplicas < 1 {
		return p, &removalError{"delete_ceph_unhealthy", "rook-ceph-tools is not Ready"}
	}
	p.HasCeph = true
	p.CephDevices = cr.devices
	if !cr.declared {
		p.CephDevices = declared
	}
	for i, d := range p.CephDevices {
		if !cephDevicePath.MatchString(d) || slices.Contains(p.CephDevices[:i], d) {
			return p, fmt.Errorf("invalid Ceph device %q", d)
		}
	}
	var dump struct {
		FSID  string
		Pools []struct{ Size int }
		OSDs  []removalOSD
	}
	if err = c.read(removeTools+"osd dump -f json", &dump); err != nil {
		return p, err
	}
	if !strings.EqualFold(dump.FSID, p.CephFSID) || dump.Pools == nil || dump.OSDs == nil {
		return p, fmt.Errorf("inconsistent Ceph OSD map")
	}
	p.CephMinNodes = 1
	for _, pool := range dump.Pools {
		p.CephMinNodes = max(p.CephMinNodes, pool.Size)
	}
	p.RemainingCephNodes = len(cr.remaining)
	if p.RemainingCephNodes < p.CephMinNodes {
		return p, &removalError{"delete_ceph_min_nodes", fmt.Sprintf("%d storage nodes would remain, need at least %d", p.RemainingCephNodes, p.CephMinNodes)}
	}
	p.osds = make(map[int]removalOSD)
	for _, o := range dump.OSDs {
		p.osds[o.OSD] = o
	}
	allOut := len(p.CephOSDs) > 0
	for _, id := range p.CephOSDs {
		if p.osds[id].In != 0 {
			allOut = false
		}
	}
	if err = c.capacity(&p); err != nil {
		return p, err
	}
	status, err := c.status(p.CephFSID)
	if err != nil {
		return p, err
	}
	return p, status.checkPGs(allOut)
}

func (c removalClient) waitSafe(p removalPlan) error {
	ctx, cancel := context.WithTimeout(c.ctx, 60*time.Minute)
	defer cancel()
	stop := context.AfterFunc(ctx, c.runner.Conn.Close)
	defer stop()
	c.ctx = ctx
	for {
		status, err := c.status(p.CephFSID)
		if err != nil {
			return err
		}
		clean := 0
		for _, pg := range status.PGMap.States {
			if pg.State == "active+clean" {
				clean += pg.Count
			}
		}
		pending := 0
		for _, id := range p.CephOSDs {
			if _, exists := p.osds[id]; !exists {
				continue
			}
			out, e := c.cmd(fmt.Sprintf("%sosd safe-to-destroy osd.%d 2>&1", removeTools, id))
			if e != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if !strings.Contains(out, "EBUSY") && !strings.Contains(out, "not safe") && !strings.Contains(out, "EAGAIN") {
					return e
				}
				pending++
			}
		}
		logger.Log.Infof("Ceph %s: PG active+clean %d/%d, misplaced %d, degraded %d, waiting for %d OSD(s)", c.target, clean, status.PGMap.Total, status.PGMap.Misplaced, status.PGMap.Degraded, pending)
		if pending == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Second):
		}
	}
}

func (c removalClient) patch(p removalPlan) error {
	cr, err := c.cluster()
	if err != nil {
		return err
	}
	if cr == nil || cr.Status.Ceph.FSID != p.CephFSID || cr.Metadata.ResourceVersion == "" {
		return fmt.Errorf("CephCluster identity changed")
	}
	if !cr.declared {
		return nil
	}
	if !slices.Equal(cr.devices, p.CephDevices) || len(cr.remaining) < p.CephMinNodes {
		return fmt.Errorf("Ceph storage topology changed")
	}
	patch, err := json.Marshal(map[string]any{
		"metadata": map[string]string{"resourceVersion": cr.Metadata.ResourceVersion},
		"spec":     map[string]any{"storage": map[string]any{"nodes": cr.remaining}},
	})
	if err != nil {
		return err
	}
	if err = c.ctx.Err(); err != nil {
		return err
	}
	_, err = c.runner.SudoCmd("set -o pipefail; echo "+base64.StdEncoding.EncodeToString(patch)+" | base64 -d | "+removeCtl+"patch cephcluster rook-ceph --type=merge --patch-file=/dev/stdin", false)
	return err
}

func (c removalClient) stopOSD(id int) error {
	deploy := "deploy/rook-ceph-osd-" + strconv.Itoa(id)
	out, err := c.cmd("scale " + deploy + " --replicas=0 2>&1")
	if err != nil && !strings.Contains(out, "(NotFound)") {
		return err
	}
	ctx, cancel := context.WithTimeout(c.ctx, 3*time.Minute)
	defer cancel()
	stop := context.AfterFunc(ctx, c.runner.Conn.Close)
	defer stop()
	for {
		if err = ctx.Err(); err != nil {
			return fmt.Errorf("stop osd.%d: %w", id, err)
		}
		var pods corev1.PodList
		if err = c.read(fmt.Sprintf("get pods -l app=rook-ceph-osd,ceph-osd-id=%d -o json", id), &pods); err != nil {
			return err
		}
		if !slices.ContainsFunc(pods.Items, func(p corev1.Pod) bool {
			return p.Status.Phase != corev1.PodSucceeded && p.Status.Phase != corev1.PodFailed
		}) {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
	_, err = c.cmd("delete " + deploy + " --ignore-not-found")
	return err
}

func (c removalClient) ifPresent(args string) error {
	out, err := c.cmd(removeTools + args + " 2>&1")
	if err != nil && (strings.Contains(out, "ENOENT") || strings.Contains(out, "does not exist") || strings.Contains(out, "already down")) {
		return nil
	}
	return err
}

func (c removalClient) remove(p removalPlan) error {
	for _, id := range p.CephOSDs {
		if p.osds[id].In == 0 {
			continue
		}
		if _, err := c.cmd(fmt.Sprintf("%sosd out osd.%d", removeTools, id)); err != nil {
			return err
		}
	}
	if err := c.waitSafe(p); err != nil {
		return err
	}
	// Backfill may take an hour. Recheck health, pool sizes, capacity and
	// placement before changing the allowlist or touching a Deployment.
	current, err := c.plan(p.CephDevices)
	if err != nil {
		return err
	}
	if current.CephFSID != p.CephFSID || !slices.Equal(current.CephOSDs, p.CephOSDs) ||
		!slices.Equal(current.CephDevices, p.CephDevices) || current.declared != p.declared {
		return fmt.Errorf("Ceph inventory changed during migration")
	}
	for _, id := range current.CephOSDs {
		if current.osds[id].In != 0 {
			return fmt.Errorf("osd.%d is no longer out", id)
		}
	}
	p = current
	if err := c.patch(p); err != nil {
		return err
	}
	for _, id := range p.CephOSDs {
		if err := c.stopOSD(id); err != nil {
			return err
		}
		o, exists := p.osds[id]
		if !exists {
			continue
		}
		if o.Up != 0 {
			if err := c.ifPresent(fmt.Sprintf("osd down osd.%d", id)); err != nil {
				return err
			}
		}
		if err := c.ifPresent(fmt.Sprintf("osd purge %d --yes-i-really-mean-it", id)); err != nil {
			return err
		}
	}
	return c.removeHost()
}

func (c removalClient) removeHost() error {
	if _, err := c.cmd("delete job rook-ceph-osd-prepare-" + c.target + " --ignore-not-found"); err != nil {
		return err
	}
	return c.ifPresent("osd crush remove " + c.target)
}

type CephRemovePreflightModule struct{ common.KubeModule }
type CephRemoveModule struct {
	common.KubeModule
	Ctx context.Context
}

type cephRemovalAction struct {
	common.KubeAction
	ctx   context.Context
	apply bool
}

func (m *CephRemovePreflightModule) Init() {
	m.Name, m.Desc = "CephRemovePreflightModule", "Validate Ceph removal"
	m.Tasks = []task.Interface{&task.RemoteTask{
		Name: "CheckCephRemoval", Desc: m.Desc, Hosts: m.Runtime.GetHostsByRole(common.Master)[:1],
		Prepare: new(common.OnlyFirstMaster), Action: &cephRemovalAction{ctx: context.Background()}, Retry: 1,
	}}
}

func (m *CephRemoveModule) Init() {
	m.Name, m.Desc = "CephRemoveModule", "Migrate and remove Ceph OSDs before drain"
	if m.Ctx == nil {
		m.Ctx = context.Background()
	}
	m.Tasks = []task.Interface{&task.RemoteTask{
		Name: "RemoveCephOSDs", Desc: m.Desc, Hosts: m.Runtime.GetHostsByRole(common.Master)[:1],
		Prepare: new(common.OnlyFirstMaster), Action: &cephRemovalAction{ctx: m.Ctx, apply: true}, Retry: 1, Timeout: 24 * time.Hour,
	}}
}

func removalTarget(c *cache.Cache, name string) string {
	if dst, ok := c.GetMustString("dstNode"); ok {
		return dst
	}
	return name
}

func (a *cephRemovalAction) Execute(rt connector.Runtime) error {
	target := removalTarget(a.PipelineCache, a.KubeConf.Arg.NodeName)
	if a.KubeConf.Arg.NodeName != "" && target != a.KubeConf.Arg.NodeName {
		return fmt.Errorf("Ceph removal target changed")
	}
	c := removalClient{a.ctx, rt.GetRunner(), target}
	var devices []string
	for _, n := range a.KubeConf.Cluster.Storage.Ceph.Nodes {
		if n.Name == target {
			devices = n.Devices
			break
		}
	}
	raw, locked := a.PipelineCache.Get(removalKey)
	previous, _ := raw.(CephRemovalInfo)
	if locked {
		devices = previous.CephDevices
	}
	p, err := c.plan(devices)
	if err != nil {
		return err
	}
	if locked {
		if previous.HasCeph && p.CephFSID != previous.CephFSID {
			return fmt.Errorf("Ceph FSID changed since preflight")
		}
		if p.HasCeph && (!previous.HasCeph || !slices.Equal(p.CephDevices, previous.CephDevices)) {
			return fmt.Errorf("Ceph devices changed since preflight")
		}
		for _, id := range p.CephOSDs {
			if !slices.Contains(previous.CephOSDs, id) {
				return fmt.Errorf("unexpected osd.%d since preflight", id)
			}
		}
		// A disappeared CRUSH child is only complete if purge also removed
		// the OSD from the OSD map. Do not infer that from a missing Pod.
		if len(p.CephOSDs) < len(previous.CephOSDs) {
			var dump struct {
				FSID string
				OSDs []removalOSD
			}
			if err := c.read(removeTools+"osd dump -f json", &dump); err != nil {
				return err
			}
			if !strings.EqualFold(dump.FSID, previous.CephFSID) || dump.OSDs == nil {
				return fmt.Errorf("cannot verify removed OSDs")
			}
			for _, o := range dump.OSDs {
				if slices.Contains(previous.CephOSDs, o.OSD) && !slices.Contains(p.CephOSDs, o.OSD) {
					return fmt.Errorf("osd.%d still exists but its host changed", o.OSD)
				}
			}
		}
	} else {
		p.CephRemovalInfo.Cache(a.PipelineCache)
	}
	if !a.apply {
		return nil
	}
	if !p.HasCeph {
		if p.bucket && previous.HasCeph {
			return c.removeHost()
		}
		return nil
	}
	return c.remove(p)
}

type CephCleanNodeDisksModule struct {
	common.KubeModule
	FSID    string
	Devices []string
}

type cleanCephNodeDisks struct {
	common.KubeAction
	target, fsid string
	devices      []string
}

func (m *CephCleanNodeDisksModule) Init() {
	m.Name, m.Desc = "CephCleanNodeDisksModule", "Clean detached BlueStore disks on the removed node"
	target, ok := m.PipelineCache.GetMustString("dstNode")
	if !ok || target == "" || (m.KubeConf.Arg.NodeName != "" && target != m.KubeConf.Arg.NodeName) {
		return
	}
	fsid, devices := m.FSID, m.Devices
	if raw, ok := m.PipelineCache.Get(removalKey); ok {
		info := raw.(CephRemovalInfo)
		if !info.HasCeph {
			return
		}
		if fsid == "" {
			fsid = info.CephFSID
		}
		if devices == nil {
			devices = info.CephDevices
		}
	} else if len(devices) == 0 {
		for _, n := range m.KubeConf.Cluster.Storage.Ceph.Nodes {
			if n.Name == target {
				devices = n.Devices
				break
			}
		}
	}
	if len(devices) == 0 {
		return
	}
	for _, h := range m.Runtime.GetHostsByRole(common.Worker) {
		if h.GetName() != target {
			continue
		}
		m.Tasks = []task.Interface{&task.RemoteTask{
			Name: "CleanDetachedOSDs", Desc: m.Desc, Hosts: []connector.Host{h}, Retry: 1,
			Action: &cleanCephNodeDisks{target: target, fsid: fsid, devices: devices},
		}}
		return
	}
}

type detachedDisk struct {
	path  string
	size  int64
	owned bool
}

func inspectDetachedDisk(rt connector.Runtime, path, fsid string) (detachedDisk, error) {
	var disk detachedDisk
	if !cephDevicePath.MatchString(path) {
		return disk, fmt.Errorf("invalid disk path %q", path)
	}
	run := rt.GetRunner().SudoCmd
	out, err := run("readlink -e "+path, false)
	if err != nil {
		return disk, err
	}
	dev := strings.TrimSpace(out)
	if !cephDevicePath.MatchString(dev) {
		return disk, fmt.Errorf("invalid resolved device %q", dev)
	}
	out, err = run("lsblk --json --bytes --output NAME,TYPE,SIZE,FSTYPE,MOUNTPOINTS "+dev, false)
	if err != nil {
		return disk, err
	}
	var ls struct {
		Blockdevices []struct {
			Type, FSType string
			Size         json.Number
			Mountpoints  []*string
			Children     []json.RawMessage
		}
	}
	if json.Unmarshal([]byte(out), &ls) != nil || len(ls.Blockdevices) != 1 {
		return disk, fmt.Errorf("cannot verify whole disk %s", dev)
	}
	b := ls.Blockdevices[0]
	size, err := b.Size.Int64()
	if err != nil || size < 10<<20 || b.Type != "disk" || len(b.Children) != 0 || b.Mountpoints == nil ||
		slices.ContainsFunc(b.Mountpoints, func(m *string) bool { return m != nil && *m != "" }) || (b.FSType != "" && b.FSType != "ceph_bluestore") {
		return disk, fmt.Errorf("refusing to erase %s: not an unused whole OSD disk", dev)
	}
	// inspectCephLabels checks every label, including the four backup offsets,
	// with blueStoreFSID. One foreign or unreadable label vetoes the entire node.
	owned, err := inspectCephLabels(rt, dev, fsid)
	if err != nil {
		return disk, fmt.Errorf("%s: %w", dev, err)
	}
	out, err = run("wipefs --no-act --json "+dev, false)
	if err != nil {
		return disk, err
	}
	var sig struct{ Signatures []struct{ Type string } }
	if json.Unmarshal([]byte(out), &sig) != nil || sig.Signatures == nil {
		return disk, fmt.Errorf("cannot verify signatures on %s", dev)
	}
	for _, s := range sig.Signatures {
		if !owned || s.Type != "ceph_bluestore" {
			return disk, fmt.Errorf("refusing to erase unverified signature on %s", dev)
		}
	}
	return detachedDisk{dev, size, owned}, nil
}

func (a *cleanCephNodeDisks) Execute(rt connector.Runtime) error {
	dst, ok := a.PipelineCache.GetMustString("dstNode")
	if !ok || dst != a.target || rt.RemoteHost().GetName() != dst || !validRemovalFSID(a.fsid) {
		return fmt.Errorf("refusing Ceph cleanup: missing or mismatched node or FSID")
	}
	if raw, ok := a.PipelineCache.Get(removalKey); ok {
		info := raw.(CephRemovalInfo)
		if info.CephFSID != a.fsid || !slices.Equal(info.CephDevices, a.devices) {
			return fmt.Errorf("disk cleanup differs from the verified removal plan")
		}
	}
	var disks []detachedDisk
	for _, path := range a.devices {
		disk, err := inspectDetachedDisk(rt, path, a.fsid)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(disks, func(d detachedDisk) bool { return d.path == disk.path }) {
			return fmt.Errorf("duplicate disk %s", disk.path)
		}
		disks = append(disks, disk)
	}
	run := rt.GetRunner().SudoCmd
	for _, d := range disks {
		if !d.owned {
			continue
		}
		// Leave the primary label intact until all backups have been removed so
		// that an interrupted attempt can still prove ownership on retry.
		commands := []string{"test -b " + d.path}
		for _, offset := range []int64{1 << 30, 10 << 30, 100 << 30, 1000 << 30} {
			if offset < d.size {
				commands = append(commands, fmt.Sprintf("dd if=/dev/zero of=%s bs=4096 seek=%d count=1 conv=fsync status=none", d.path, offset/4096))
			}
		}
		commands = append(commands, "dd if=/dev/zero of="+d.path+" bs=1M count=10 conv=fsync status=none", "wipefs -a "+d.path)
		if _, err := run(strings.Join(commands, " && "), false); err != nil {
			return err
		}
		check, err := inspectDetachedDisk(rt, d.path, a.fsid)
		if err != nil {
			return err
		}
		if check.owned {
			return fmt.Errorf("BlueStore label still present on %s", d.path)
		}
	}
	_, err := run("rm -rf /var/lib/rook", false)
	return err
}
