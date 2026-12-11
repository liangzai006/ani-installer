package webui

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
)

type ClusterInfo struct {
	Exists       bool       `json:"exists"`
	State        string     `json:"state"`
	Name         string     `json:"name"`
	Context      string     `json:"context"`
	Endpoint     string     `json:"endpoint"`
	Kubeconfig   string     `json:"kubeconfig"`
	Version      string     `json:"version"`
	Nodes        []NodeInfo `json:"nodes"`
	ConfigYAML   string     `json:"configYaml,omitempty"`
	ConfigSource string     `json:"configSource,omitempty"`
	Error        string     `json:"error,omitempty"`
}

type NodeInfo struct {
	Name        string   `json:"name"`
	IP          string   `json:"ip"`
	Roles       []string `json:"roles"`
	Ready       bool     `json:"ready"`
	Version     string   `json:"version"`
	OS          string   `json:"os"`
	Runtime     string   `json:"runtime"`
	CPU         string   `json:"cpu"`
	MemoryBytes int64    `json:"memoryBytes"`
}

// Query the current kubeconfig only. Opening the page does not initialize KK's
// SSH runtime or execute an installation pipeline.
func (s *Server) cluster(w http.ResponseWriter, r *http.Request) {
	info := ClusterInfo{State: "none", Nodes: []NodeInfo{}}
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	if s.opts.Kubeconfig != "" {
		rules.ExplicitPath = s.opts.Kubeconfig
	} else {
		var precedence []string
		for _, root := range []string{s.opts.WorkDir, filepath.Dir(s.opts.Binary)} {
			paths, _ := filepath.Glob(filepath.Join(root, "kubekey", "config-*"))
			precedence = append(precedence, paths...)
		}
		rules.Precedence = append(precedence, rules.Precedence...)
	}
	config, err := rules.Load()
	if err != nil {
		info.Error = "读取 kubeconfig 失败：" + err.Error()
		sendJSON(w, 200, info)
		return
	}
	if len(config.Clusters) == 0 {
		sendJSON(w, 200, info)
		return
	}
	info.Exists, info.State, info.Context = true, "unreachable", config.CurrentContext
	context := config.Contexts[config.CurrentContext]
	if context == nil {
		info.Error = "kubeconfig 未选择有效的 current-context"
		sendJSON(w, 200, info)
		return
	}
	info.Name = context.Cluster
	if cluster := config.Clusters[context.Cluster]; cluster != nil {
		info.Endpoint, info.Kubeconfig = cluster.Server, cluster.LocationOfOrigin
	}
	info.ConfigYAML, info.ConfigSource = s.clusterConfig(info.Endpoint)
	if info.ConfigYAML != "" {
		var header struct {
			Metadata struct {
				Name string `yaml:"name"`
			} `yaml:"metadata"`
		}
		_ = yaml.Unmarshal([]byte(info.ConfigYAML), &header)
		if header.Metadata.Name != "" {
			info.Name = header.Metadata.Name
		}
	}
	rest, err := clientcmd.NewNonInteractiveClientConfig(*config, config.CurrentContext, &clientcmd.ConfigOverrides{}, rules).ClientConfig()
	if err != nil {
		info.Error = err.Error()
		sendJSON(w, 200, info)
		return
	}
	rest.Timeout = 5 * time.Second
	client, err := kubernetes.NewForConfig(rest)
	if err != nil {
		info.Error = err.Error()
		sendJSON(w, 200, info)
		return
	}
	nodes, err := client.CoreV1().Nodes().List(r.Context(), metav1.ListOptions{})
	if err != nil {
		info.Error = "无法读取集群节点：" + err.Error()
		sendJSON(w, 200, info)
		return
	}
	info.State = "connected"
	for _, node := range nodes.Items {
		n := NodeInfo{Name: node.Name, Roles: []string{}, Version: node.Status.NodeInfo.KubeletVersion, OS: node.Status.NodeInfo.OSImage, Runtime: node.Status.NodeInfo.ContainerRuntimeVersion, CPU: node.Status.Capacity.Cpu().String(), MemoryBytes: node.Status.Capacity.Memory().Value()}
		for _, address := range node.Status.Addresses {
			if address.Type == corev1.NodeInternalIP {
				n.IP = address.Address
				break
			}
		}
		for label := range node.Labels {
			if role, ok := strings.CutPrefix(label, "node-role.kubernetes.io/"); ok {
				n.Roles = append(n.Roles, role)
			}
		}
		if len(n.Roles) == 0 {
			n.Roles = []string{"worker"}
		}
		sort.Strings(n.Roles)
		for _, condition := range node.Status.Conditions {
			if condition.Type == corev1.NodeReady {
				n.Ready = condition.Status == corev1.ConditionTrue
			}
		}
		info.Nodes = append(info.Nodes, n)
	}
	sort.Slice(info.Nodes, func(i, j int) bool { return info.Nodes[i].Name < info.Nodes[j].Name })
	if len(info.Nodes) > 0 {
		info.Version = info.Nodes[0].Version
	}
	sendJSON(w, 200, info)
}

// Reuse the original inventory or a completed task snapshot. The draft alone
// is not evidence that a cluster has been installed.
func (s *Server) clusterConfig(endpoint string) (string, string) {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return "", ""
	}
	host := parsed.Hostname()
	var paths []string
	for _, task := range s.manager.list() {
		if task.State == "succeeded" && (task.Operation == "install" || task.Operation == "add-nodes") {
			paths = append(paths, filepath.Join(s.manager.dir(task.ID), "cluster.yaml"))
		}
	}
	for _, pattern := range []string{"config*.yaml", "config*.yml", "cluster*.yaml", "cluster*.yml"} {
		found, _ := filepath.Glob(filepath.Join(s.opts.WorkDir, pattern))
		paths = append(paths, found...)
	}
	paths = append(paths, filepath.Join(s.stateDir, "manage-cluster.yaml"), filepath.Join(s.stateDir, "cluster.yaml"))
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var conf struct {
			Kind string          `yaml:"kind"`
			Spec api.ClusterSpec `yaml:"spec"`
		}
		if yaml.Unmarshal(raw, &conf) != nil || conf.Kind != "Cluster" {
			continue
		}
		if host != "" && (conf.Spec.ControlPlaneEndpoint.Address == host || conf.Spec.ControlPlaneEndpoint.Domain == host) {
			return string(raw), path
		}
		for _, node := range conf.Spec.Hosts {
			if host != "" && (node.Address == host || node.InternalAddress == host) {
				return string(raw), path
			}
		}
	}
	return "", ""
}
