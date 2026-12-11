/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package metricsserver

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"time"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/kubeletserving"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/yaml"
)

type ReadANIKubeletCertificate struct {
	common.KubeAction
	optional bool
}

func (a *ReadANIKubeletCertificate) Execute(rt connector.Runtime) error {
	if a.optional {
		if enabled, ok := a.ModuleCache.GetMustBool("ani-metrics-server-installed"); !ok || !enabled {
			return nil
		}
	}
	// Read only the public part of kubelet's combined PEM; never copy its key.
	out, err := rt.GetRunner().SudoCmd("if test -s /var/lib/kubelet/pki/kubelet-server-current.pem; then sed -n '/^-----BEGIN CERTIFICATE-----$/,/^-----END CERTIFICATE-----$/p' /var/lib/kubelet/pki/kubelet-server-current.pem; fi", false)
	if err != nil {
		return err
	}
	a.ModuleCache.Set("kubelet-public-"+rt.RemoteHost().GetName(), out)
	return nil
}

type PrepareANIKubeletServing struct {
	common.KubeAction
	optional bool
}

func (a *PrepareANIKubeletServing) Execute(rt connector.Runtime) error {
	if a.optional {
		if enabled, ok := a.ModuleCache.GetMustBool("ani-metrics-server-installed"); !ok || !enabled {
			return nil
		}
	}
	hosts := rt.GetHostsByRole(common.K8s)
	var values map[string]interface{}
	if err := yaml.Unmarshal(a.KubeConf.Cluster.Kubernetes.KubeletConfiguration.Raw, &values); err != nil || values["serverTLSBootstrap"] != true {
		return fmt.Errorf("metrics-server requires spec.kubernetes.kubeletConfiguration.serverTLSBootstrap: true")
	}
	if len(hosts) == 0 {
		return fmt.Errorf("metrics-server requires declared Kubernetes nodes")
	}
	for _, host := range hosts {
		if len(validation.IsDNS1123Subdomain(host.GetName())) != 0 || net.ParseIP(host.GetInternalAddress()) == nil {
			return fmt.Errorf("metrics-server requires each node's name and internal address")
		}
	}
	config, err := clientcmd.BuildConfigFromFlags("", filepath.Join(rt.GetWorkDir(), fmt.Sprintf("config-%s", rt.GetObjName())))
	if err != nil {
		return err
	}
	config.Timeout = 15 * time.Second
	client, err := kubernetes.NewForConfig(config)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	// Do not replace a metrics API already belonging to another release.
	raw, err := client.CoreV1().RESTClient().Get().AbsPath("/apis/apiregistration.k8s.io/v1/apiservices/v1beta1.metrics.k8s.io").DoRaw(ctx)
	if err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	if err == nil {
		var existing struct {
			Metadata metav1.ObjectMeta `json:"metadata"`
		}
		if err := json.Unmarshal(raw, &existing); err != nil {
			return err
		}
		if existing.Metadata.Annotations["meta.helm.sh/release-name"] != "ani-metrics-server" || existing.Metadata.Annotations["meta.helm.sh/release-namespace"] != "kube-system" {
			return fmt.Errorf("metrics APIService belongs to another release")
		}
	}
	source, err := client.CoreV1().ConfigMaps("kube-system").Get(ctx, "kube-root-ca.crt", metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("read cluster CA: %w", err)
	}
	ca := []byte(source.Data["ca.crt"])
	roots := x509.NewCertPool()
	if strings.Contains(string(ca), "PRIVATE KEY") || !roots.AppendCertsFromPEM(ca) {
		return fmt.Errorf("cluster CA ConfigMap lacks public certificates")
	}
	nodes := map[string]net.IP{}
	existing := map[string]bool{}
	for _, host := range hosts {
		node, err := client.CoreV1().Nodes().Get(ctx, host.GetName(), metav1.GetOptions{})
		if err != nil {
			return err
		}
		ip, matched := net.ParseIP(host.GetInternalAddress()), false
		for _, address := range node.Status.Addresses {
			matched = matched || address.Type == corev1.NodeInternalIP && ip.Equal(net.ParseIP(address.Address))
		}
		if !matched {
			return fmt.Errorf("declared node %s internal address differs from Kubernetes Node", host.GetName())
		}
		nodes[host.GetName()] = ip
		if data, ok := a.ModuleCache.GetMustString("kubelet-public-" + host.GetName()); ok && kubeletserving.TrustedCertificate([]byte(data), host.GetName(), ip, roots) {
			existing[host.GetName()] = true
		}
	}
	if err := kubeletserving.Reconcile(ctx, client, nodes, roots, existing, 2*time.Second); err != nil {
		return err
	}
	return kubeletserving.PublishCA(ctx, client, "kube-system", "ani-metrics-server-kubelet-ca", "ani-metrics-server", string(ca))
}

// Kubelet serving follows the existing native node configuration.
func SkipMetricsNodeReconcile(cluster *api.ClusterSpec) bool {
	if cluster == nil {
		return true
	}
	var values map[string]interface{}
	if err := yaml.Unmarshal(cluster.Kubernetes.KubeletConfiguration.Raw, &values); err != nil {
		return true
	}
	return values["serverTLSBootstrap"] != true
}

type DetectANIMetricsServer struct{ common.KubeAction }

func (a *DetectANIMetricsServer) Execute(rt connector.Runtime) error {
	config, err := clientcmd.BuildConfigFromFlags("", filepath.Join(rt.GetWorkDir(), fmt.Sprintf("config-%s", rt.GetObjName())))
	if err != nil {
		return err
	}
	config.Timeout = 15 * time.Second
	client, err := kubernetes.NewForConfig(config)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	enabled, err := HasANIMetricsCA(ctx, client)
	if err != nil {
		return err
	}
	a.ModuleCache.Set("ani-metrics-server-installed", enabled)
	return nil
}

func HasANIMetricsCA(ctx context.Context, client kubernetes.Interface) (bool, error) {
	cm, err := client.CoreV1().ConfigMaps("kube-system").Get(ctx, "ani-metrics-server-kubelet-ca", metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return cm.Annotations["kubekey.kubesphere.io/addon"] == "ani-metrics-server", nil
}

type InstallMetricsServer struct{ common.KubeAction }

func (a *InstallMetricsServer) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/metrics-server")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	runner := anishared.NewLocalRunner(rt)
	cmd := "helm upgrade --install ani-metrics-server " + chart + " --namespace kube-system" + options + " --wait --wait-for-jobs --timeout 10m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install metrics-server: %w", err)
	}
	return nil
}
