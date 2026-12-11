/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package registryca

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"strings"
	"time"
)

const ownerAnnotation = "kubekey.kubesphere.io/addon"

func Bundle(ca, system string, now time.Time) (string, error) {
	// Require only CA certificate PEMs from the KK-owned file; reject keys.
	remaining := []byte(ca)
	count := 0
	for len(bytes.TrimSpace(remaining)) > 0 {
		remaining = bytes.TrimSpace(remaining)
		if !bytes.HasPrefix(remaining, []byte("-----BEGIN CERTIFICATE-----")) {
			return "", fmt.Errorf("bootstrap registry CA must contain only public certificates")
		}
		block, rest := pem.Decode(remaining)
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 {
			return "", fmt.Errorf("invalid bootstrap registry CA")
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil || !cert.IsCA || !cert.BasicConstraintsValid || cert.KeyUsage&x509.KeyUsageCertSign == 0 || now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) {
			return "", fmt.Errorf("bootstrap registry CA is invalid or expired")
		}
		count++
		remaining = rest
	}
	roots := x509.NewCertPool()
	if count == 0 || strings.Contains(system, "PRIVATE KEY") || !roots.AppendCertsFromPEM([]byte(system)) {
		return "", fmt.Errorf("invalid system public CA bundle")
	}
	return strings.TrimSpace(system) + "\n" + strings.TrimSpace(ca) + "\n", nil
}
func Publish(ctx context.Context, client kubernetes.Interface, namespace, name, owner, bundle string) error {
	maps := client.CoreV1().ConfigMaps(namespace)
	current, err := maps.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = maps.Create(ctx, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace, Annotations: map[string]string{ownerAnnotation: owner}}, Data: map[string]string{"ca-certificates.crt": bundle}}, metav1.CreateOptions{})
		return err
	}
	if err != nil {
		return err
	}
	if current.Annotations[ownerAnnotation] != owner {
		return fmt.Errorf("bootstrap registry CA ConfigMap %s is not owned by addon %s", current.Name, owner)
	}
	if len(current.Data) == 1 && current.Data["ca-certificates.crt"] == bundle && len(current.BinaryData) == 0 {
		return nil
	}
	// Update only our managed ConfigMap, retaining its metadata and resource version.
	current.Data = map[string]string{"ca-certificates.crt": bundle}
	current.BinaryData = nil
	_, err = maps.Update(ctx, current, metav1.UpdateOptions{})
	return err
}
