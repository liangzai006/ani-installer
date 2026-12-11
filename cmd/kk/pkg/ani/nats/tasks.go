/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package nats

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"time"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

const NatsNamespace = "ani-platform"

type PrepareNATSCredential struct{ common.KubeAction }

func (a *PrepareNATSCredential) Execute(rt connector.Runtime) error {
	config, err := clientcmd.BuildConfigFromFlags("", filepath.Join(rt.GetWorkDir(), fmt.Sprintf("config-%s", rt.GetObjName())))
	if err != nil {
		return fmt.Errorf("load Kubernetes credentials for NATS: %w", err)
	}
	config.Timeout = 30 * time.Second
	client, err := kubernetes.NewForConfig(config)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return EnsureNATSCredential(ctx, client)
}

// Keep the previously bound token; never regenerate credentials for existing data.
func EnsureNATSCredential(ctx context.Context, client kubernetes.Interface) error {
	ns := NatsNamespace
	if _, err := client.CoreV1().Namespaces().Get(ctx, ns, metav1.GetOptions{}); err != nil {
		return fmt.Errorf("NATS namespace is not ready: %w", err)
	}
	sts, err := client.AppsV1().StatefulSets(ns).Get(ctx, "nats", metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		sts = nil
	} else if err != nil {
		return err
	}
	if sts != nil && (sts.Annotations["meta.helm.sh/release-name"] != "nats" || sts.Annotations["meta.helm.sh/release-namespace"] != ns) {
		return fmt.Errorf("NATS StatefulSet belongs to another release")
	}
	pvc, err := client.CoreV1().PersistentVolumeClaims(ns).Get(ctx, "nats-js-nats-0", metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		pvc = nil
	} else if err != nil {
		return err
	}
	secrets := client.CoreV1().Secrets(ns)
	secret, err := secrets.Get(ctx, "ani-nats-auth", metav1.GetOptions{})
	if err == nil {
		if len(secret.Data["token"]) == 0 {
			return fmt.Errorf("NATS credential lacks token")
		}
		if pvc != nil && sts == nil {
			return fmt.Errorf("NATS PVC exists without its workload")
		}
		return nil
	}
	if !apierrors.IsNotFound(err) {
		return err
	}
	if sts != nil || pvc != nil {
		return fmt.Errorf("NATS credential missing for existing workload or PVC")
	}
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return err
	}
	_, err = secrets.Create(ctx, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "ani-nats-auth", Namespace: ns}, Type: corev1.SecretTypeOpaque, Data: map[string][]byte{"token": []byte("n" + hex.EncodeToString(random))}}, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		current, getErr := secrets.Get(ctx, "ani-nats-auth", metav1.GetOptions{})
		if getErr != nil {
			return getErr
		}
		if len(current.Data["token"]) == 0 {
			return fmt.Errorf("concurrent NATS credential lacks token")
		}
		return nil
	}
	return err
}

type InstallNATS struct{ common.KubeAction }

func (a *InstallNATS) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/nats")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.image.registry")
	if err != nil {
		return err
	}
	runner := anishared.NewLocalRunner(rt)
	cmd := "helm upgrade --install nats " + chart + " --namespace " + NatsNamespace + options + " --wait --timeout 15m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install ANI NATS: %w", err)
	}
	return nil
}
