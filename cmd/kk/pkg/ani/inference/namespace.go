/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package inference

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

type PrepareInferenceNamespace struct{ common.KubeAction }

func (a *PrepareInferenceNamespace) Execute(rt connector.Runtime) error {
	cfg, err := clientcmd.BuildConfigFromFlags("", filepath.Join(rt.GetWorkDir(), fmt.Sprintf("config-%s", rt.GetObjName())))
	if err != nil {
		return err
	}
	cfg.Timeout = 15 * time.Second
	client, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	namespace, err := client.CoreV1().Namespaces().Get(ctx, "ani-system", metav1.GetOptions{})
	if err != nil {
		return err
	}
	const key, value = "ani.liangzai006.io/environment", "ani-inference-batch2"
	if old := namespace.Labels[key]; old != "" && old != value {
		return fmt.Errorf("ANI namespace has a different inference gateway label")
	}
	if namespace.Labels[key] == value {
		return nil
	}
	namespace = namespace.DeepCopy()
	if namespace.Labels == nil {
		namespace.Labels = map[string]string{}
	}
	namespace.Labels[key] = value
	_, err = client.CoreV1().Namespaces().Update(ctx, namespace, metav1.UpdateOptions{})
	return err
}
