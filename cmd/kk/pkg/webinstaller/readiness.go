package webinstaller

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

// ClusterReadiness reads Kubernetes node and component status without creating resources.
func ClusterReadiness(ctx context.Context, rt *common.KubeRuntime) error {
	cfg, err := clientcmd.BuildConfigFromFlags("", filepath.Join(rt.GetWorkDir(), "config-"+rt.GetObjName()))
	if err != nil {
		return err
	}
	client, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	var last error
	for {
		if last = clusterReady(ctx, client, rt); last == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("readiness gate: %w", last)
		case <-time.After(5 * time.Second):
		}
	}
}
func clusterReady(ctx context.Context, c *kubernetes.Clientset, rt *common.KubeRuntime) error {
	nodes, err := c.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return err
	}
	expected := len(rt.GetHostsByRole(common.K8s))
	if len(nodes.Items) < expected {
		return fmt.Errorf("nodes: %d/%d", len(nodes.Items), expected)
	}
	for _, node := range nodes.Items {
		ready := false
		for _, cond := range node.Status.Conditions {
			if cond.Type == corev1.NodeReady && cond.Status == corev1.ConditionTrue {
				ready = true
			}
		}
		if !ready {
			return fmt.Errorf("node %s is not Ready", node.Name)
		}
	}
	deploy := func(ns, name string) error {
		d, err := c.AppsV1().Deployments(ns).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		if d.Status.ReadyReplicas < 1 {
			return fmt.Errorf("%s/%s is not ready", ns, name)
		}
		return nil
	}
	daemon := func(ns, name string) error {
		d, err := c.AppsV1().DaemonSets(ns).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		if d.Status.DesiredNumberScheduled == 0 || d.Status.NumberReady < d.Status.DesiredNumberScheduled {
			return fmt.Errorf("%s/%s is not ready", ns, name)
		}
		return nil
	}
	if err = deploy("kube-system", "coredns"); err != nil {
		return err
	}
	if rt.Cluster.Kubernetes.EnableNodelocaldns() {
		if err = daemon("kube-system", "nodelocaldns"); err != nil {
			return err
		}
	}
	if rt.Cluster.Network.Plugin == common.KCN {
		for _, n := range []string{"kcn-cni-ds", "kcn-ovs-ds"} {
			if err = daemon("kcn-system", n); err != nil {
				return err
			}
		}
	}
	return nil
}
