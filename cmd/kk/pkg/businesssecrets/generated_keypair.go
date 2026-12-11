/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package businesssecrets

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
)

// Private key format matches openssl genpkey; public key is the standard
// base64 representation of the raw 32-byte Ed25519 key used by Accelerator.
func generatedPublicKey(secret *corev1.Secret, key string) ([]byte, error) {
	if secret.Type != corev1.SecretTypeOpaque {
		return nil, fmt.Errorf("private key Secret %s has the wrong type", secret.Name)
	}
	block, rest := pem.Decode(secret.Data[key])
	if block == nil || block.Type != "PRIVATE KEY" || len(bytes.TrimSpace(rest)) != 0 {
		return nil, fmt.Errorf("private key Secret %s is not a PKCS#8 PEM key", secret.Name)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	private, ok := parsed.(ed25519.PrivateKey)
	if err != nil || !ok || len(private) != ed25519.PrivateKeySize || !bytes.Equal(private, ed25519.NewKeyFromSeed(private[:32])) {
		return nil, fmt.Errorf("private key Secret %s is not a valid Ed25519 key", secret.Name)
	}
	public := private.Public().(ed25519.PublicKey)
	return []byte(base64.StdEncoding.EncodeToString(public)), nil
}

func ensureGeneratedKeyPair(ctx context.Context, core coreclient.CoreV1Interface, namespace string, spec Spec, protected bool) error {
	secrets := core.Secrets(namespace)
	private, privateErr := secrets.Get(ctx, spec.Name, metav1.GetOptions{})
	if privateErr != nil && !apierrors.IsNotFound(privateErr) {
		return fmt.Errorf("read private key Secret %s: %w", spec.Name, privateErr)
	}
	public, publicErr := secrets.Get(ctx, spec.PublicSecret, metav1.GetOptions{})
	if publicErr != nil && !apierrors.IsNotFound(publicErr) {
		return fmt.Errorf("read public key Secret %s: %w", spec.PublicSecret, publicErr)
	}
	if apierrors.IsNotFound(privateErr) {
		if protected || publicErr == nil {
			return fmt.Errorf("private key Secret %s is missing; refusing to replace an existing identity", spec.Name)
		}
		_, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		der, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			return err
		}
		private = &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: spec.Name, Namespace: namespace}, Type: corev1.SecretTypeOpaque, Data: map[string][]byte{spec.Key: pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})}}
		private, err = secrets.Create(ctx, private, metav1.CreateOptions{})
		if apierrors.IsAlreadyExists(err) {
			private, err = secrets.Get(ctx, spec.Name, metav1.GetOptions{})
		}
		if err != nil {
			return fmt.Errorf("persist private key Secret %s: %w", spec.Name, err)
		}
	}
	expected, err := generatedPublicKey(private, spec.Key)
	if err != nil {
		return err
	}
	if publicErr == nil {
		if public.Type != corev1.SecretTypeOpaque || !bytes.Equal(public.Data[spec.PublicKey], expected) {
			return fmt.Errorf("public key Secret %s does not match the private key", spec.PublicSecret)
		}
		return nil
	}
	if protected {
		return fmt.Errorf("public key Secret %s is missing for an existing workload", spec.PublicSecret)
	}
	public = &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: spec.PublicSecret, Namespace: namespace}, Type: corev1.SecretTypeOpaque, Data: map[string][]byte{spec.PublicKey: expected}}
	_, err = secrets.Create(ctx, public, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		public, err = secrets.Get(ctx, spec.PublicSecret, metav1.GetOptions{})
		if err == nil && (public.Type != corev1.SecretTypeOpaque || !bytes.Equal(public.Data[spec.PublicKey], expected)) {
			return fmt.Errorf("concurrent public key Secret %s does not match the private key", spec.PublicSecret)
		}
	}
	if err != nil {
		return fmt.Errorf("persist public key Secret %s: %w", spec.PublicSecret, err)
	}
	return nil
}
