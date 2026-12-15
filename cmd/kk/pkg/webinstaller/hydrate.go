package webinstaller

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/clusteridentity"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/cache"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/files"
	kkube "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/kubernetes"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

type ClusterObservation struct {
	Known              bool
	Exists             bool
	UID                string
	Version            string
	KubeConfig         string
	NodesInfo          map[string]string
	RegisteredIdentity *clusteridentity.Identity
}

// ObserveCluster uses only Kubernetes GET/LIST calls. Missing registration is never replaced by the namespace UID.
func ObserveCluster(ctx context.Context, client kubernetes.Interface, kubeconfig string) (ClusterObservation, error) {
	ns, err := client.CoreV1().Namespaces().Get(ctx, "kube-system", metav1.GetOptions{})
	if err != nil {
		return ClusterObservation{}, fmt.Errorf("cluster UID unavailable")
	}
	nodes, err := client.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return ClusterObservation{}, fmt.Errorf("cluster nodes unavailable")
	}
	o := ClusterObservation{Known: true, Exists: true, UID: string(ns.UID), KubeConfig: kubeconfig, NodesInfo: map[string]string{}}
	for _, node := range nodes.Items {
		o.NodesInfo[node.Name] = node.Status.NodeInfo.KubeletVersion
		for _, address := range node.Status.Addresses {
			if address.Type == corev1.NodeInternalIP {
				o.NodesInfo[address.Address] = address.Address
			}
		}
		if o.Version == "" {
			o.Version = node.Status.NodeInfo.KubeletVersion
		}
	}
	cm, err := client.CoreV1().ConfigMaps(clusteridentity.Namespace).Get(ctx, clusteridentity.ConfigMap, metav1.GetOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return ClusterObservation{}, fmt.Errorf("cluster registration unavailable")
	}
	if err == nil && cm.Data["cluster.json"] != "" {
		var identity clusteridentity.Identity
		if json.Unmarshal([]byte(cm.Data["cluster.json"]), &identity) != nil || identity.ClusterID == "" {
			return ClusterObservation{}, fmt.Errorf("cluster registration invalid")
		}
		o.RegisteredIdentity = &identity
	}
	return o, nil
}

type HydrateOptions struct {
	Runtime          *common.KubeRuntime
	PipelineCache    *cache.Cache
	Binaries         bool
	RegistryBinaries bool
	ClusterStatus    bool
	Registration     bool
	Observation      ClusterObservation
}

// Hydrate only reads local binaries and an already obtained read-only observation.
func Hydrate(_ context.Context, o HydrateOptions) error {
	if o.Runtime == nil || o.Runtime.Cluster == nil || o.PipelineCache == nil {
		return fmt.Errorf("runtime and pipeline cache are required")
	}
	var binaryMaps map[string]map[string]*files.KubeBinary
	if o.Binaries && o.RegistryBinaries {
		return fmt.Errorf("pipeline binary caches must be isolated")
	}
	if o.Binaries {
		var err error
		binaryMaps, err = readBinaries(o.Runtime)
		if err != nil {
			return err
		}
	}
	if o.RegistryBinaries {
		var err error
		binaryMaps, err = readRegistryBinaries(o.Runtime)
		if err != nil {
			return err
		}
	}
	if o.ClusterStatus && !o.Observation.Known {
		return fmt.Errorf("cluster status unknown")
	}
	if o.Registration && o.Observation.RegisteredIdentity == nil {
		return fmt.Errorf("registered cluster identity unavailable")
	}
	for arch, binaries := range binaryMaps {
		o.PipelineCache.Set(common.KubeBinaries+"-"+arch, binaries)
	}
	if o.ClusterStatus {
		status := kkube.NewKubernetesStatus()
		status.Version = o.Observation.Version
		status.KubeConfig = o.Observation.KubeConfig
		if o.Observation.NodesInfo != nil {
			status.NodesInfo = o.Observation.NodesInfo
		}
		if o.Observation.Exists {
			status.ClusterInfo = "observed"
		}
		o.PipelineCache.Set(common.ClusterStatus, status)
		o.PipelineCache.Set(common.ClusterExist, o.Observation.Exists)
	}
	if o.Registration {
		o.PipelineCache.Set("ani-cluster-identity", o.Observation.RegisteredIdentity)
	}
	return nil
}

type binaryVersion struct{ name, version string }

func clusterBinaryVersions(spec *api.ClusterSpec, withBuildx bool) []binaryVersion {
	version := spec.Kubernetes.Version
	if version == "" {
		version = api.DefaultKubeVersion
	}
	list := []binaryVersion{{"kubeadm", version}, {"kubelet", version}, {"kubectl", version}, {"helm", api.DefaultHelmVersion}, {"kubecni", api.DefaultCniVersion}, {"crictl", api.DefaultCrictlVersion}, {"etcd", api.DefaultEtcdVersion}}
	if spec.Kubernetes.ContainerManager == api.Docker {
		list = append(list, binaryVersion{"docker", api.DefaultDockerVersion})
		if spec.Kubernetes.IsAtLeastV124() {
			list = append(list, binaryVersion{"cri-dockerd", api.DefaultCriDockerdVersion})
		}
		if withBuildx {
			list = append(list, binaryVersion{common.Buildx, api.DefaultBuildxVersion})
		}
	} else if spec.Kubernetes.ContainerManager == api.Containerd {
		list = append(list, binaryVersion{"containerd", api.DefaultContainerdVersion}, binaryVersion{"runc", api.DefaultRuncVersion})
	}
	if spec.Network.Plugin == "calico" {
		list = append(list, binaryVersion{"calicoctl", api.DefaultCalicoVersion})
	}
	return list
}

func readBinaries(rt *common.KubeRuntime) (map[string]map[string]*files.KubeBinary, error) {
	arches := map[string]bool{}
	for _, host := range rt.Cluster.Hosts {
		if host.Arch != "amd64" && host.Arch != "arm64" {
			return nil, fmt.Errorf("node architecture unavailable")
		}
		arches[host.Arch] = true
	}
	if len(arches) == 0 {
		return nil, fmt.Errorf("node architecture unavailable")
	}
	out := map[string]map[string]*files.KubeBinary{}
	for arch := range arches {
		out[arch] = map[string]*files.KubeBinary{}
		for _, entry := range clusterBinaryVersions(rt.Cluster, rt.Arg.WithBuildx) {
			b := files.NewKubeBinary(entry.name, arch, entry.version, rt.GetWorkDir(), nil)
			if err := b.SHA256Check(); err != nil {
				return nil, fmt.Errorf("binary %s (%s) unavailable or checksum invalid", entry.name, arch)
			}
			out[arch][entry.name] = b
		}
	}
	return out, nil
}

// ReadKubeconfig reads the existing installer kubeconfig without writing it.
func ReadKubeconfig(rt *common.KubeRuntime) (string, error) {
	b, err := os.ReadFile(filepath.Join(rt.GetWorkDir(), "config-"+rt.GetObjName()))
	if err != nil {
		return "", fmt.Errorf("kubeconfig unavailable")
	}
	return string(b), nil
}

// ObserveRuntimeCluster checks the first control-plane node without changing it.
func ObserveRuntimeCluster(ctx context.Context, rt *common.KubeRuntime) (ClusterObservation, error) {
	masters := rt.GetHostsByRole(common.Master)
	if len(masters) == 0 {
		return ClusterObservation{}, fmt.Errorf("control-plane node unavailable")
	}
	m := masters[0]
	conn, err := rt.GetConnector().Connect(m)
	if err != nil {
		return ClusterObservation{}, fmt.Errorf("connect to control-plane: %w", err)
	}
	runner := &connector.Runner{Conn: conn, Host: m}
	marker, err := runner.SudoCmd("if [ -e /etc/kubernetes/admin.conf ] || [ -e /etc/kubernetes/manifests/kube-apiserver.yaml ]; then printf present; else printf absent; fi", false)
	if err != nil {
		return ClusterObservation{}, fmt.Errorf("cluster state unavailable")
	}
	switch marker {
	case "absent":
		return ClusterObservation{Known: true}, nil
	case "present":
	default:
		return ClusterObservation{}, fmt.Errorf("cluster state unknown")
	}
	remoteUID, err := runner.SudoCmd("/usr/local/bin/kubectl --kubeconfig=/etc/kubernetes/admin.conf get namespace kube-system -o jsonpath='{.metadata.uid}'", false)
	if err != nil || strings.TrimSpace(remoteUID) == "" {
		return ClusterObservation{}, fmt.Errorf("cluster UID unavailable")
	}
	kubeconfig, err := runner.SudoCmd("cat /etc/kubernetes/admin.conf", false)
	if err != nil {
		return ClusterObservation{}, fmt.Errorf("cluster kubeconfig unavailable")
	}
	config, err := clientcmd.RESTConfigFromKubeConfig([]byte(kubeconfig))
	if err != nil {
		return ClusterObservation{}, fmt.Errorf("cluster kubeconfig invalid")
	}
	config.Timeout = 15 * time.Second
	client, err := kubernetes.NewForConfig(config)
	if err != nil {
		return ClusterObservation{}, fmt.Errorf("cluster client unavailable")
	}
	observation, err := ObserveCluster(ctx, client, kubeconfig)
	if err != nil || observation.UID != strings.TrimSpace(remoteUID) {
		return ClusterObservation{}, fmt.Errorf("cluster UID unavailable or inconsistent")
	}
	return observation, nil
}

func registryBinaryVersions(registryType string) []binaryVersion {
	if registryType == common.Harbor {
		return []binaryVersion{{"harbor", api.DefaultHarborVersion}, {"docker", api.DefaultDockerVersion}, {"compose", api.DefaultDockerComposeVersion}}
	}
	return []binaryVersion{{"registry", api.DefaultRegistryVersion}}
}

func readRegistryBinaries(rt *common.KubeRuntime) (map[string]map[string]*files.KubeBinary, error) {
	hosts := rt.GetHostsByRole(common.Registry)
	if len(hosts) == 0 {
		return nil, fmt.Errorf("registry host unavailable")
	}
	arch := hosts[0].GetArch()
	if arch != "amd64" && arch != "arm64" {
		return nil, fmt.Errorf("registry architecture unavailable")
	}
	out := map[string]*files.KubeBinary{}
	for _, entry := range registryBinaryVersions(rt.Cluster.Registry.Type) {
		b := files.NewKubeBinary(entry.name, arch, entry.version, rt.GetWorkDir(), nil)
		if err := b.SHA256Check(); err != nil {
			return nil, fmt.Errorf("registry binary %s (%s) unavailable or checksum invalid", entry.name, arch)
		}
		out[entry.name] = b
	}
	return map[string]map[string]*files.KubeBinary{arch: out}, nil
}

// VerifyLocalCluster checks the kubeconfig that subsequent local modules will use.
func VerifyLocalCluster(ctx context.Context, rt *common.KubeRuntime, expectedUID string) error {
	kubeconfig, err := ReadKubeconfig(rt)
	if err != nil {
		return err
	}
	config, err := clientcmd.RESTConfigFromKubeConfig([]byte(kubeconfig))
	if err != nil {
		return fmt.Errorf("local kubeconfig invalid")
	}
	config.Timeout = 15 * time.Second
	client, err := kubernetes.NewForConfig(config)
	if err != nil {
		return fmt.Errorf("local kubeconfig unavailable")
	}
	ns, err := client.CoreV1().Namespaces().Get(ctx, "kube-system", metav1.GetOptions{})
	if err != nil || string(ns.UID) != expectedUID {
		return fmt.Errorf("local kubeconfig cluster UID unavailable or differs")
	}
	return nil
}
