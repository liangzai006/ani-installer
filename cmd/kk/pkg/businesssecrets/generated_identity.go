/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package businesssecrets

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
)

// CheckIdentity and RecordIdentity preserve a component's existing identity.
func CheckIdentity(ctx context.Context, core coreclient.CoreV1Interface, namespace string, spec Spec) error {
	return checkGeneratedIdentity(ctx, core, namespace, spec)
}
func RecordIdentity(ctx context.Context, core coreclient.CoreV1Interface, namespace string, spec Spec) error {
	return recordGeneratedIdentity(ctx, core, namespace, spec)
}

// IdentityDigest returns a stable digest of the selected Secret data.
func IdentityDigest(secret *corev1.Secret, spec Spec) (string, error) {
	data := map[string][]byte{}
	for _, key := range generatedSecretKeys(spec) {
		if len(secret.Data[key]) == 0 {
			return "", fmt.Errorf("Secret %s lacks key %s", spec.Name, key)
		}
		data[key] = secret.Data[key]
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(encoded)), nil
}

func checkGeneratedIdentity(ctx context.Context, core coreclient.CoreV1Interface, namespace string, spec Spec) error {
	if !spec.RetainIdentity {
		return nil
	}
	marker, err := core.ConfigMaps(namespace).Get(ctx, spec.Name+"-identity", metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read Secret identity record %s: %w", spec.Name, err)
	}
	secret, err := core.Secrets(namespace).Get(ctx, spec.Name, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("Secret %s is missing or unavailable; restore its identity", spec.Name)
	}
	digest, err := IdentityDigest(secret, spec)
	if err != nil {
		return err
	}
	if marker.Immutable == nil || !*marker.Immutable || marker.Data["secret"] != spec.Name || marker.Data["secretUID"] != string(secret.UID) || marker.Data["sha256"] != digest {
		return fmt.Errorf("Secret %s differs from its identity record", spec.Name)
	}
	return nil
}

func recordGeneratedIdentity(ctx context.Context, core coreclient.CoreV1Interface, namespace string, spec Spec) error {
	if !spec.RetainIdentity {
		return nil
	}
	secret, err := core.Secrets(namespace).Get(ctx, spec.Name, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("read Secret %s for identity record: %w", spec.Name, err)
	}
	digest, err := IdentityDigest(secret, spec)
	if err != nil {
		return err
	}
	yes := true
	_, err = core.ConfigMaps(namespace).Create(ctx, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: spec.Name + "-identity", Namespace: namespace}, Immutable: &yes, Data: map[string]string{"secret": spec.Name, "secretUID": string(secret.UID), "sha256": digest}}, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		return checkGeneratedIdentity(ctx, core, namespace, spec)
	}
	if err != nil {
		return fmt.Errorf("record Secret identity %s: %w", spec.Name, err)
	}
	return nil
}
