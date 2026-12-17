package webinstaller

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/task"
	corev1 "k8s.io/api/core/v1"
)

type scaleCeph struct {
	Enabled   bool                  `json:"enabled"`
	FSID      string                `json:"fsid"`
	Phase     string                `json:"phase"`
	Nodes     []api.CephStorageNode `json:"nodes"`
	automatic bool
	version   string
	objects   []map[string]any
}

func readScaleCeph(raw []byte) (scaleCeph, error) {
	var cr struct {
		Metadata struct{ ResourceVersion string }
		Spec     struct {
			Storage struct {
				UseAllNodes, UseAllDevices bool
				Nodes                      []map[string]any
			}
		}
		Status struct {
			Phase string
			Ceph  struct{ FSID string }
		}
	}
	if err := json.Unmarshal(raw, &cr); err != nil {
		return scaleCeph{}, err
	}
	st := cr.Spec.Storage
	c := scaleCeph{Enabled: true, FSID: strings.ToLower(cr.Status.Ceph.FSID), Phase: cr.Status.Phase,
		version: cr.Metadata.ResourceVersion, automatic: st.UseAllNodes || st.UseAllDevices, objects: st.Nodes, Nodes: []api.CephStorageNode{}}
	for _, obj := range st.Nodes {
		name, _ := obj["name"].(string)
		node := api.CephStorageNode{Name: name}
		if obj["useAllDevices"] == true {
			c.automatic = true
		}
		devices, _ := obj["devices"].([]any)
		for _, d := range devices {
			device, _ := d.(map[string]any)
			path, _ := device["name"].(string)
			node.Devices = append(node.Devices, path)
		}
		c.Nodes = append(c.Nodes, node)
	}
	return c, nil
}

var scaleDevice = regexp.MustCompile(`^/dev/((sd|vd|xvd|hd)[a-z]+|nvme[0-9]+n[0-9]+|mmcblk[0-9]+|disk/by-(id|path)/[a-zA-Z0-9_.:+-]+)$`)
var scaleFSID = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

func cephPaths(nodes []api.CephStorageNode, name string) []string {
	for _, node := range nodes {
		if node.Name == name {
			return node.Devices
		}
	}
	return nil
}

// Only append to the live topology. A stale baseline cannot replace an old
// path, and an existing device can never be submitted as a new one.
func (c scaleCeph) merge(base, add []api.CephStorageNode, members map[string]bool) ([]api.CephStorageNode, error) {
	if !c.Enabled || c.automatic || !scaleFSID.MatchString(c.FSID) || c.FSID == "00000000-0000-0000-0000-000000000000" {
		return nil, invalidField("ceph", "scale_ceph")
	}
	if len(base) > 0 && len(base) != len(c.Nodes) {
		return nil, invalidField("ceph.nodes", "scale_ceph_changed")
	}
	var result []api.CephStorageNode
	index := map[string]int{}
	for _, n := range c.Nodes {
		paths := cephPaths(base, n.Name)
		if len(base) > 0 && len(paths) != len(n.Devices) {
			return nil, invalidField(n.Name, "scale_ceph_changed")
		}
		for i, d := range n.Devices {
			if !scaleDevice.MatchString(d) || slices.Contains(n.Devices[:i], d) || len(base) > 0 && !slices.Contains(paths, d) {
				return nil, invalidField(n.Name, "scale_ceph_changed")
			}
		}
		if _, dup := index[n.Name]; dup || !members[n.Name] || len(n.Devices) == 0 {
			return nil, invalidField("ceph.nodes", "scale_ceph")
		}
		index[n.Name] = len(result)
		result = append(result, api.CephStorageNode{Name: n.Name, Devices: slices.Clone(n.Devices)})
	}
	for _, n := range add {
		if !members[n.Name] || len(n.Devices) == 0 {
			return nil, invalidField("cephAdditions", "scale_ceph")
		}
		i, ok := index[n.Name]
		if !ok {
			i = len(result)
			index[n.Name] = i
			result = append(result, api.CephStorageNode{Name: n.Name})
		}
		for _, d := range n.Devices {
			if !scaleDevice.MatchString(d) || slices.Contains(result[i].Devices, d) {
				return nil, invalidField(n.Name, "scale_ceph")
			}
			result[i].Devices = append(result[i].Devices, d)
		}
	}
	return result, nil
}

type scaleCephPreflightModule struct {
	common.KubeModule
	state *scaleState
}

func (m *scaleCephPreflightModule) Init() {
	m.Name = "CephPreflight"
	for _, h := range m.Runtime.GetAllHosts() {
		paths := cephPaths(m.KubeConf.Cluster.Storage.Ceph.Nodes, h.GetName())
		if len(paths) == 0 {
			continue
		}
		check := &scaleDiskCheck{paths: paths, existing: cephPaths(m.state.OriginalCeph, h.GetName()), fsid: m.state.FSID}
		m.Tasks = append(m.Tasks, &task.RemoteTask{Name: "CheckCephDisks", Desc: "检查 Ceph 设备 " + h.GetName(), Hosts: []connector.Host{h}, Action: check})
	}
}

type scaleDiskCheck struct {
	common.KubeAction
	paths, existing []string
	fsid            string
}

func (a *scaleDiskCheck) Execute(rt connector.Runtime) error {
	run := rt.GetRunner().SudoCmd
	seen := map[string]bool{}
	for _, path := range a.paths {
		out, err := run("readlink -e "+path, false)
		dev := strings.TrimSpace(out)
		if err != nil || !scaleDevice.MatchString(dev) || seen[dev] {
			return fmt.Errorf("invalid or duplicate disk %s", path)
		}
		seen[dev] = true
		add := !slices.Contains(a.existing, path)
		out, err = run("lsblk -bdnro SIZE "+dev, false)
		if err != nil {
			return err
		}
		size, e := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
		if e != nil || size < 4096 {
			return fmt.Errorf("unknown disk size for %s", dev)
		}
		// BlueStore labels contain a length-prefixed ceph_fsid key and UUID.
		owned := false
		for _, offset := range []int64{0, 1 << 30, 10 << 30, 100 << 30, 1000 << 30} {
			if offset >= size {
				break
			}
			cmd := fmt.Sprintf("set -o pipefail; dd if=%s iflag=skip_bytes,count_bytes skip=%d count=4096 status=none | base64 -w0", dev, offset)
			out, err = run(cmd, false)
			if err != nil {
				return err
			}
			label, e := base64.StdEncoding.DecodeString(strings.TrimSpace(out))
			if e != nil {
				return e
			}
			if !bytes.HasPrefix(label, []byte("bluestore block device\n")) {
				continue
			}
			if add || !bytes.Contains(label, []byte("\x09\x00\x00\x00ceph_fsid\x24\x00\x00\x00"+a.fsid)) {
				return fmt.Errorf("%s has an unexpected BlueStore label", path)
			}
			owned = true
		}
		if !add {
			if !owned {
				return fmt.Errorf("cannot verify Ceph FSID on %s", path)
			}
			continue
		}
		out, err = run(probeDisksCommand+" "+dev, false)
		if err != nil {
			return err
		}
		disks, err := parseDisksOutput(out)
		if err != nil || len(disks) != 1 || disks[0].Unavailable != "" {
			return fmt.Errorf("%s is not an unused whole disk", path)
		}
		out, err = run("wipefs --no-act --json "+dev, false)
		if err != nil {
			return err
		}
		var result struct{ Signatures []json.RawMessage }
		if json.Unmarshal([]byte(out), &result) != nil || result.Signatures == nil || len(result.Signatures) != 0 {
			return fmt.Errorf("cannot confirm %s is free of signatures", path)
		}
	}
	return nil
}

type scaleCephExpandModule struct {
	common.KubeModule
	state *scaleState
	ctx   context.Context
}

func (m *scaleCephExpandModule) Init() {
	m.Name = "CephExpand"
	m.Tasks = []task.Interface{&task.RemoteTask{Name: "ExpandCeph", Desc: "追加存储并等待 OSD 就绪", Hosts: m.Runtime.GetHostsByRole(common.Master)[:1],
		Action: &scaleCephExpand{ctx: m.ctx, state: m.state}, Timeout: 21 * time.Minute}}
}

type scaleCephExpand struct {
	common.KubeAction
	ctx   context.Context
	state *scaleState
}

const scaleCephCtl = "/usr/local/bin/kubectl --kubeconfig=/etc/kubernetes/admin.conf --request-timeout=15s -n rook-ceph "

// Merge patch replaces arrays. Retain the original Rook objects including
// per-device options, and append only the devices authorized by this run.
func (a *scaleCephExpand) Execute(rt connector.Runtime) error {
	run := rt.GetRunner().SudoCmd
	wanted := a.KubeConf.Cluster.Storage.Ceph.Nodes
	ctx, cancel := context.WithTimeout(a.ctx, 20*time.Minute)
	defer cancel()
	for first := true; ; first = false {
		out, err := run(scaleCephCtl+"get cephcluster rook-ceph -o json", false)
		if err != nil {
			return err
		}
		c, err := readScaleCeph([]byte(out))
		if err != nil {
			return err
		}
		if c.FSID != a.state.FSID || c.automatic {
			return fmt.Errorf("Ceph cluster identity or storage mode changed")
		}
		if !reflect.DeepEqual(c.Nodes, wanted) {
			if !first || c.version == "" || !reflect.DeepEqual(c.Nodes, a.state.OriginalCeph) {
				return fmt.Errorf("Ceph storage changed since preflight")
			}
			// merge() preserved the live order and only appended devices.
			for i, n := range wanted {
				if i >= len(c.objects) {
					c.objects = append(c.objects, map[string]any{"name": n.Name})
				}
				devices, _ := c.objects[i]["devices"].([]any)
				for _, d := range n.Devices[len(devices):] {
					devices = append(devices, map[string]string{"name": d})
				}
				c.objects[i]["devices"] = devices
			}
			spec := map[string]any{"storage": map[string]any{"nodes": c.objects}}
			if len(c.Nodes) < 3 && len(wanted) >= 3 {
				spec["mon"] = map[string]int{"count": 3}
				spec["mgr"] = map[string]int{"count": 2}
			}
			patch, err := json.Marshal(map[string]any{"metadata": map[string]string{"resourceVersion": c.version}, "spec": spec})
			if err != nil {
				return err
			}
			cmd := "echo " + base64.StdEncoding.EncodeToString(patch) + " | base64 -d | " + scaleCephCtl + "patch cephcluster rook-ceph --type=merge --patch-file=/dev/stdin"
			if err = ctx.Err(); err != nil {
				return err
			}
			if _, err = run(cmd, false); err != nil {
				return err
			}
		} else if c.Phase == "Ready" {
			out, err = run(scaleCephCtl+"get pods -l app=rook-ceph-osd -o json", false)
			if err != nil {
				return err
			}
			var pods corev1.PodList
			if err = json.Unmarshal([]byte(out), &pods); err != nil {
				return err
			}
			counts := map[string]int{}
			seen := map[string]bool{}
			for _, p := range pods.Items {
				if p.DeletionTimestamp != nil {
					continue
				}
				for _, cond := range p.Status.Conditions {
					if cond.Type == corev1.PodReady && cond.Status == corev1.ConditionTrue {
						id := p.Labels["ceph-osd-id"]
						if id == "" {
							id = p.Name
						}
						if !seen[id] {
							counts[p.Spec.NodeName]++
							seen[id] = true
						}
					}
				}
			}
			ready := true
			for _, n := range wanted {
				if len(n.Devices) > len(cephPaths(a.state.OriginalCeph, n.Name)) && counts[n.Name] < len(n.Devices) {
					ready = false
				}
			}
			if ready {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for Ceph and OSDs: %w", ctx.Err())
		case <-time.After(10 * time.Second):
		}
	}
}
