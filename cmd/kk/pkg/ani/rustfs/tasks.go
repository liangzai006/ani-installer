/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package rustfs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/localexec"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

type PrepareRustFSCredential struct{ common.KubeAction }

func (a *PrepareRustFSCredential) Execute(rt connector.Runtime) error {
	config, err := clientcmd.BuildConfigFromFlags("", filepath.Join(rt.GetWorkDir(), fmt.Sprintf("config-%s", rt.GetObjName())))
	if err != nil {
		return fmt.Errorf("load Kubernetes credentials for RustFS: %w", err)
	}
	config.Timeout = 30 * time.Second
	client, err := kubernetes.NewForConfig(config)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return EnsureRustFSCredential(ctx, client)
}

func EnsureRustFSCredential(ctx context.Context, client kubernetes.Interface) error {
	const ns = "ani-platform"
	if _, err := client.CoreV1().Namespaces().Get(ctx, ns, metav1.GetOptions{}); err != nil {
		return fmt.Errorf("RustFS namespace is not ready: %w", err)
	}
	deployment, err := client.AppsV1().Deployments(ns).Get(ctx, "ani-rustfs", metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		deployment = nil
	} else if err != nil {
		return err
	}
	if deployment != nil && (deployment.Annotations["meta.helm.sh/release-name"] != "ani-rustfs" || deployment.Annotations["meta.helm.sh/release-namespace"] != ns) {
		return fmt.Errorf("RustFS Deployment belongs to another release")
	}
	sts, err := client.AppsV1().StatefulSets(ns).Get(ctx, "ani-rustfs", metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		sts = nil
	} else if err != nil {
		return err
	}
	if sts != nil && (sts.Annotations["meta.helm.sh/release-name"] != "ani-rustfs" || sts.Annotations["meta.helm.sh/release-namespace"] != ns) {
		return fmt.Errorf("RustFS StatefulSet belongs to another release")
	}
	var pvc *corev1.PersistentVolumeClaim
	for _, pvcName := range []string{"ani-rustfs-data", "data-rustfs-0-ani-rustfs-0", "data-ani-rustfs-0"} {
		found, getErr := client.CoreV1().PersistentVolumeClaims(ns).Get(ctx, pvcName, metav1.GetOptions{})
		if apierrors.IsNotFound(getErr) {
			continue
		}
		if getErr != nil {
			return getErr
		}
		pvc = found
		break
	}
	secrets := client.CoreV1().Secrets(ns)
	check := func(secret *corev1.Secret) error {
		for _, key := range []string{"RUSTFS_ACCESS_KEY", "RUSTFS_SECRET_KEY"} {
			if len(secret.Data[key]) == 0 {
				return fmt.Errorf("RustFS root credential lacks %s", key)
			}
		}
		return nil
	}
	secret, err := secrets.Get(ctx, "ani-rustfs-root", metav1.GetOptions{})
	if err == nil {
		if err := check(secret); err != nil {
			return err
		}
		if pvc != nil && deployment == nil && sts == nil {
			if pvc.Annotations["meta.helm.sh/release-name"] != "ani-rustfs" || pvc.Annotations["meta.helm.sh/release-namespace"] != ns {
				return fmt.Errorf("RustFS PVC belongs to another release")
			}
		}
		return nil
	}
	if !apierrors.IsNotFound(err) {
		return err
	}
	if deployment != nil || sts != nil || pvc != nil {
		return fmt.Errorf("RustFS credential missing for existing workload or PVC")
	}
	data := make(map[string][]byte)
	for _, key := range []string{"RUSTFS_ACCESS_KEY", "RUSTFS_SECRET_KEY"} {
		size := 16
		if key == "RUSTFS_SECRET_KEY" {
			size = 32
		}
		random := make([]byte, size)
		if _, err := rand.Read(random); err != nil {
			return err
		}
		data[key] = []byte(hex.EncodeToString(random))
	}
	_, err = secrets.Create(ctx, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "ani-rustfs-root", Namespace: ns}, Type: corev1.SecretTypeOpaque, Data: data}, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		current, getErr := secrets.Get(ctx, "ani-rustfs-root", metav1.GetOptions{})
		if getErr != nil {
			return getErr
		}
		return check(current)
	}
	return err
}

type InstallRustFS struct{ common.KubeAction }

func (a *InstallRustFS) Execute(rt connector.Runtime) error {
	chart := anishared.ShellQuote(anishared.MaterialPath(rt, "ani/charts/rustfs"))
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	public := a.KubeConf.Cluster.ANI.Public
	var origins []string
	for _, origin := range []string{public.ConsoleURL, public.BossURL} {
		if origin != "" {
			origins = append(origins, origin)
		}
	}
	if len(origins) > 0 {
		overrides, err := anishared.HelmOverrideOptions(map[string]interface{}{"corsAllowedOrigins": origins})
		if err != nil {
			return err
		}
		options += overrides
	}
	runner := anishared.NewLocalRunner(rt)
	distributed, replicas, drivesPerNode := rustfsTopology(runner)
	if distributed {
		options += fmt.Sprintf(" --set mode.standalone.enabled=false --set mode.distributed.enabled=true --set replicaCount=%d --set drivesPerNode=%d --set pdb.create=true", replicas, drivesPerNode)
	} else {
		options += " --set mode.standalone.enabled=true --set mode.distributed.enabled=false --set replicaCount=1 --set pdb.create=false"
	}
	_, err = runner.Cmd("helm upgrade --install ani-rustfs "+chart+" --namespace ani-platform"+options+" --wait --wait-for-jobs --timeout 15m", true)
	return err
}

func rustfsTopology(runner localexec.Runner) (bool, int, int) {
	if out, err := runner.Cmd("kubectl -n ani-platform get statefulset ani-rustfs -o json --ignore-not-found", false); err == nil && strings.TrimSpace(out) != "" {
		var sts appsv1.StatefulSet
		if json.Unmarshal([]byte(out), &sts) == nil && sts.Name == "ani-rustfs" {
			replicas := 3
			if sts.Spec.Replicas != nil && *sts.Spec.Replicas >= 2 {
				replicas = int(*sts.Spec.Replicas)
			}
			drives := 0
			for _, claim := range sts.Spec.VolumeClaimTemplates {
				if claim.Name == "data" || strings.HasPrefix(claim.Name, "data-rustfs-") {
					drives++
				}
			}
			if drives < 1 {
				drives = 2
			}
			return true, replicas, drives
		}
	}
	if out, err := runner.Cmd("kubectl -n ani-platform get deployment ani-rustfs -o jsonpath='{.metadata.name}' --ignore-not-found", false); err == nil && strings.TrimSpace(out) == "ani-rustfs" {
		return false, 1, 1
	}
	out, err := runner.Cmd("kubectl get nodes -o json", false)
	var nodes corev1.NodeList
	if err != nil || json.Unmarshal([]byte(out), &nodes) != nil {
		return false, 1, 1
	}
	ready := 0
	for i := range nodes.Items {
		node := &nodes.Items[i]
		if node.Spec.Unschedulable || slices.ContainsFunc(node.Spec.Taints, func(t corev1.Taint) bool {
			return (t.Key == "node-role.kubernetes.io/control-plane" || t.Key == "node-role.kubernetes.io/master") &&
				(t.Effect == corev1.TaintEffectNoSchedule || t.Effect == corev1.TaintEffectNoExecute)
		}) {
			continue
		}
		if slices.ContainsFunc(node.Status.Conditions, func(c corev1.NodeCondition) bool {
			return c.Type == corev1.NodeReady && c.Status == corev1.ConditionTrue
		}) {
			ready++
			if ready == 3 {
				return true, 3, 2
			}
		}
	}
	return false, 1, 1
}
