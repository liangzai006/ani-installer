/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package certmanager

import (
	"context"
	"crypto/x509"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

type PublishANIInternalCA struct{ common.KubeAction }

func (a *PublishANIInternalCA) Execute(rt connector.Runtime) error {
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
	return EnsureANIInternalCA(ctx, client)
}

func EnsureANIInternalCA(ctx context.Context, client kubernetes.Interface) error {
	const namespace, name = "ani-system", "ani-internal-service-ca"
	secret, err := client.CoreV1().Secrets("cert-manager").Get(ctx, "ani-root-ca", metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("read ANI root CA: %w", err)
	}
	ca := string(secret.Data["tls.crt"])
	if strings.Contains(ca, "PRIVATE KEY") || !x509.NewCertPool().AppendCertsFromPEM([]byte(ca)) {
		return fmt.Errorf("ANI root Secret lacks a public CA")
	}
	maps := client.CoreV1().ConfigMaps(namespace)
	current, err := maps.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = maps.Create(ctx, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace}, Data: map[string]string{"ca.crt": ca}}, metav1.CreateOptions{})
		return err
	}
	if err != nil {
		return err
	}
	if current.Data["ca.crt"] == ca {
		return nil
	}
	current = current.DeepCopy()
	if current.Data == nil {
		current.Data = map[string]string{}
	}
	current.Data["ca.crt"] = ca
	_, err = maps.Update(ctx, current, metav1.UpdateOptions{})
	return err
}
