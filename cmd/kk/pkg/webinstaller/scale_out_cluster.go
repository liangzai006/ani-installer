package webinstaller

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

type scaleClusterNode struct {
	Name          string   `json:"name"`
	Address       string   `json:"address"`
	IP            string   `json:"ip"`
	Roles         []string `json:"roles"`
	Ready         bool     `json:"ready"`
	Unschedulable bool     `json:"unschedulable"`
	uid           string
	GPU           string   `json:"gpu"`
	CephDevices   []string `json:"cephDevices"`
	HasCephMon    bool     `json:"hasCephMon,omitempty"`
}
type scaleSSH struct {
	User string `json:"user"`
	Port int    `json:"port"`
	Auth string `json:"auth"`
}
type scaleCluster struct {
	Ready         bool               `json:"ready"`
	Name          string             `json:"clusterName"`
	UID           string             `json:"clusterUID"`
	Version       string             `json:"kubeVersion"`
	HasBaseline   bool               `json:"hasBaseline"`
	DefaultSSH    scaleSSH           `json:"defaultSSH"`
	Active        string             `json:"activeRunID"`
	Last          string             `json:"lastRunID"`
	Nodes         []scaleClusterNode `json:"nodes"`
	EtcdCount     int                `json:"etcdCount"`
	Ceph          scaleCeph          `json:"ceph"`
	ScaleLocked   bool               `json:"scaleLocked,omitempty"`
	DeleteLocked  bool               `json:"deleteLocked,omitempty"`
	CephAutomatic bool               `json:"cephAutomatic,omitempty"`
	ActiveDelete  string             `json:"activeDeleteRunID,omitempty"`
	LastDelete    string             `json:"lastDeleteRunID,omitempty"`
	client        kubernetes.Interface
	observation   ClusterObservation
}

func (d scaleStore) configFile(base *Config) (string, error) {
	if base != nil && len(validation.IsDNS1123Subdomain(base.Cluster.Name)) == 0 {
		path := filepath.Join(d.work, "config-"+base.Cluster.Name)
		if f, err := os.Stat(path); err == nil && f.Mode().IsRegular() {
			return path, nil
		}
	}
	paths, err := filepath.Glob(filepath.Join(d.work, "config-*"))
	if err != nil || len(paths) != 1 {
		return "", fmt.Errorf("expected one cluster kubeconfig")
	}
	return paths[0], nil
}
func scaleGPU(labels map[string]string) string {
	for _, vendor := range []struct{ name, pci string }{{"nvidia", "10de"}, {"hygon", "1d94"}, {"denglin", "1e27"}} {
		for k, v := range labels {
			k, v = strings.ToLower(k), strings.ToLower(v)
			if v == "false" || v == "0" {
				continue
			}
			if strings.Contains(k, "pci-"+vendor.pci) || strings.Contains(k, vendor.name+".com/") ||
				(strings.Contains(k, "gpu") || strings.Contains(k, "accelerator")) && (strings.Contains(k, vendor.name) || strings.Contains(v, vendor.name)) {
				return vendor.name
			}
		}
	}
	return ""
}
func scaleMaster(spec *api.ClusterSpec, name string) bool {
	return hasRole(spec, name, "master") || hasRole(spec, name, "control-plane")
}
func scaleMember(spec *api.ClusterSpec, name string) bool {
	return scaleMaster(spec, name) || hasRole(spec, name, "worker")
}
func nodeUnschedulable(n corev1.Node) bool {
	if n.Spec.Unschedulable {
		return true
	}
	for _, t := range n.Spec.Taints {
		if t.Effect != corev1.TaintEffectNoSchedule && t.Effect != corev1.TaintEffectNoExecute {
			continue
		}
		if t.Key == "node-role.kubernetes.io/control-plane" || t.Key == "node-role.kubernetes.io/master" || t.Key == corev1.TaintNodeUnschedulable {
			return true
		}
	}
	return false
}

func (d scaleStore) observe(ctx context.Context, base *Config) (*scaleCluster, error) {
	path, err := d.configFile(base)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg, err := clientcmd.RESTConfigFromKubeConfig(raw)
	if err != nil {
		return nil, err
	}
	cfg.Timeout = 10 * time.Second
	client, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	ns, err := client.CoreV1().Namespaces().Get(ctx, "kube-system", metav1.GetOptions{})
	if err != nil || ns.UID == "" {
		return nil, fmt.Errorf("cluster UID unavailable")
	}
	nodes, err := client.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	c := &scaleCluster{client: client, Name: strings.TrimPrefix(filepath.Base(path), "config-"), UID: string(ns.UID), Nodes: []scaleClusterNode{}, HasBaseline: base != nil}
	version, err := client.Discovery().ServerVersion()
	if err != nil {
		return nil, err
	}
	c.Version = version.GitVersion
	c.observation = ClusterObservation{Known: true, Exists: true, UID: c.UID, Version: c.Version, KubeConfig: string(raw), NodesInfo: map[string]string{}}
	c.Ceph.Nodes = []api.CephStorageNode{}
	cr, err := client.CoreV1().RESTClient().Get().AbsPath("/apis/ceph.rook.io/v1/namespaces/rook-ceph/cephclusters/rook-ceph").Do(ctx).Raw()
	if err == nil {
		c.Ceph, err = readScaleCeph(cr)
		if err != nil {
			return nil, err
		}
	} else if !apierrors.IsNotFound(err) {
		return nil, err
	}
	c.CephAutomatic = c.Ceph.automatic
	monHosts := map[string]bool{}
	if c.Ceph.Enabled {
		pods, err := client.CoreV1().Pods("rook-ceph").List(ctx, metav1.ListOptions{LabelSelector: "app=rook-ceph-mon"})
		if err != nil {
			return nil, err
		}
		for _, p := range pods.Items {
			if p.DeletionTimestamp == nil && p.Status.Phase != corev1.PodSucceeded && p.Status.Phase != corev1.PodFailed {
				monHosts[p.Spec.NodeName] = true
			}
		}
	}
	hosts := map[string]api.HostCfg{}
	if base != nil {
		for i, h := range api.SetDefaultHostsCfg(&base.Cluster.Spec) {
			hosts[h.Name] = h
			if hasRole(&base.Cluster.Spec, h.Name, "etcd") {
				c.EtcdCount++
			}
			if i == 0 {
				auth := "password"
				if h.PrivateKey != "" {
					auth = "privateKey"
				} else if h.PrivateKeyPath != "" {
					auth = "privateKeyPath"
				}
				c.DefaultSSH = scaleSSH{User: h.User, Port: h.Port, Auth: auth}
			}
		}
	}
	for _, n := range nodes.Items {
		node := scaleClusterNode{uid: string(n.UID), Unschedulable: nodeUnschedulable(n), Name: n.Name, Address: hosts[n.Name].Address, GPU: scaleGPU(n.Labels), CephDevices: []string{}}
		node.HasCephMon = monHosts[n.Name]
		if node.GPU == "" {
			node.GPU = hosts[n.Name].GPU
		}
		var extIP string
		for _, a := range n.Status.Addresses {
			if a.Type == corev1.NodeInternalIP && node.IP == "" {
				node.IP = a.Address
			} else if a.Type == corev1.NodeExternalIP && extIP == "" {
				extIP = a.Address
			}
		}
		if node.Address == "" {
			if extIP != "" {
				node.Address = extIP
			} else {
				node.Address = node.IP
			}
		}
		for _, cond := range n.Status.Conditions {
			if cond.Type == corev1.NodeReady {
				node.Ready = cond.Status == corev1.ConditionTrue
			}
		}
		c.observation.NodesInfo[node.Name] = n.Status.NodeInfo.KubeletVersion
		c.observation.NodesInfo[node.IP] = node.IP
		roles := map[string]bool{}
		for label, value := range n.Labels {
			role, ok := strings.CutPrefix(label, "node-role.kubernetes.io/")
			if label == "kubernetes.io/role" {
				role, ok = value, value != ""
			}
			if !ok {
				continue
			}
			if role == "master" {
				role = "control-plane"
			}
			roles[role] = true
		}
		if base != nil {
			for _, role := range []string{"worker", "etcd", "registry"} {
				if hasRole(&base.Cluster.Spec, n.Name, role) {
					roles[role] = true
				}
			}
		} else if roles["etcd"] {
			c.EtcdCount++
		}
		if !roles["control-plane"] {
			roles["worker"] = true
		}
		for role := range roles {
			node.Roles = append(node.Roles, role)
		}
		sort.Strings(node.Roles)
		node.CephDevices = append(node.CephDevices, cephPaths(c.Ceph.Nodes, n.Name)...)
		if base != nil && len(node.CephDevices) == 0 {
			node.CephDevices = append(node.CephDevices, cephPaths(base.Cluster.Spec.Storage.Ceph.Nodes, n.Name)...)
		}
		c.Nodes = append(c.Nodes, node)
	}
	sort.Slice(c.Nodes, func(i, j int) bool { return c.Nodes[i].Name < c.Nodes[j].Name })
	c.Ready = true
	return c, nil
}

func (c *scaleCluster) matches(cfg *Config, uid string) error {
	spec := &cfg.Cluster.Spec
	if uid != c.UID || cfg.Cluster.Name != c.Name || (spec.Kubernetes.Version != "" && strings.TrimPrefix(spec.Kubernetes.Version, "v") != strings.TrimPrefix(c.Version, "v")) {
		return invalidField("clusterUID", "scale_identity")
	}
	if len(spec.RoleGroups["master"])+len(spec.RoleGroups["control-plane"]) == 0 || spec.ControlPlaneEndpoint.IsInternalLBEnabled() && spec.ControlPlaneEndpoint.Address != "" {
		return invalidField("spec.controlPlaneEndpoint", "scale_inventory")
	}
	if (spec.Etcd.Type == "" || spec.Etcd.Type == api.KubeKey) && len(spec.RoleGroups["etcd"]) == 0 {
		return invalidField("spec.roleGroups.etcd", "etcd_required")
	}
	expected := map[string]string{}
	for _, h := range api.SetDefaultHostsCfg(spec) {
		if scaleMember(spec, h.Name) {
			expected[h.Name] = h.InternalAddress
		}
	}
	if len(expected) != len(c.Nodes) || len(c.Nodes) == 0 {
		return invalidField("spec.hosts", "scale_inventory")
	}
	for _, n := range c.Nodes {
		if n.IP == "" || expected[n.Name] != n.IP || slices.Contains(n.Roles, "control-plane") != scaleMaster(spec, n.Name) {
			return invalidField("spec.hosts", "scale_inventory")
		}
	}
	return nil
}
