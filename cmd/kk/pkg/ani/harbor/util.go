/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package harbor

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
)

const HarborProbeLabel = "kubekey.kubesphere.io/harbor-check"

func HarborNamespace(a *HarborConfig) string {
	if a.Namespace == "" {
		return "default"
	}
	return a.Namespace
}

func CleanupHarborPod(client kubernetes.Interface, namespace, name, token string, uid types.UID) error {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	pods := client.CoreV1().Pods(namespace)
	pod, err := pods.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find Harbor test Pod for cleanup: %w", err)
	}
	if pod.UID == "" || pod.Labels[HarborProbeLabel] != token || (uid != "" && pod.UID != uid) {
		return fmt.Errorf("Harbor test Pod was replaced; refusing cleanup of the replacement")
	}
	uid, zero := pod.UID, int64(0)
	if err := pods.Delete(ctx, name, metav1.DeleteOptions{GracePeriodSeconds: &zero, Preconditions: &metav1.Preconditions{UID: &uid}}); err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("delete Harbor test Pod: %w", err)
	}
	return anishared.PollMetrics(ctx, time.Second, func() error {
		current, err := pods.Get(ctx, name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) || (err == nil && current.UID != uid) {
			return nil
		}
		return fmt.Errorf("Harbor test Pod cleanup has not completed")
	})
}

func HarborRandom() (string, error) {
	data := make([]byte, 16)
	_, err := rand.Read(data)
	return hex.EncodeToString(data), err
}
