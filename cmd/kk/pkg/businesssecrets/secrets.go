/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package businesssecrets

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/kubernetes"
	appsclient "k8s.io/client-go/kubernetes/typed/apps/v1"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/tools/clientcmd"
	"path/filepath"
	"time"
)

type Spec struct {
	Name, Key                               string
	Keys                                    []string
	Length                                  int
	Encoding, Type, PublicSecret, PublicKey string
	RetainIdentity                          bool
	StatefulSet, Deployment, PVC            string
}
type Config struct {
	Name, Namespace  string
	GeneratedSecrets []Spec
}

func Prepare(rt connector.Runtime, config Config) error {
	if err := validateGeneratedSecrets(&config); err != nil {
		return err
	}
	rest, err := clientcmd.BuildConfigFromFlags("", filepath.Join(rt.GetWorkDir(), fmt.Sprintf("config-%s", rt.GetObjName())))
	if err != nil {
		return err
	}
	rest.Timeout = 15 * time.Second
	client, err := kubernetes.NewForConfig(rest)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return ensureAddonSecrets(ctx, client.CoreV1(), client.AppsV1(), &config)
}

func validateGeneratedSecrets(addon *Config) error {
	if len(addon.GeneratedSecrets) == 0 {
		return nil
	}
	if len(validation.IsDNS1123Label(addon.Namespace)) != 0 {
		return fmt.Errorf("invalid generated Secret namespace")
	}
	seen := map[string]bool{}
	for _, s := range addon.GeneratedSecrets {
		if s.Length != 0 && (s.Length < 16 || s.Length > 128) {
			return fmt.Errorf("generated Secret %s length must be 0 or between 16 and 128", s.Name)
		}
		if len(validation.IsDNS1123Subdomain(s.Name)) != 0 || (s.PVC != "" && len(validation.IsDNS1123Subdomain(s.PVC)) != 0) || (s.StatefulSet != "" && s.PVC == "") || seen[s.Name] ||
			(s.StatefulSet == "") == (s.Deployment == "") || (s.StatefulSet != "" && len(validation.IsDNS1123Subdomain(s.StatefulSet)) != 0) ||
			(s.Deployment != "" && len(validation.IsDNS1123Subdomain(s.Deployment)) != 0) || (s.Key != "" && len(s.Keys) != 0) || (s.Key == "" && len(s.Keys) == 0) {
			return fmt.Errorf("invalid or duplicated generated Secret %q or protected workload", s.Name)
		}
		if s.Type != "" && s.Type != "ed25519" || s.Encoding != "" && s.Encoding != "raw" || s.Encoding == "raw" && s.Length == 0 {
			return fmt.Errorf("invalid generator for Secret %s", s.Name)
		}
		if s.RetainIdentity && len(s.Name) > 230 {
			return fmt.Errorf("Secret name is too long for its identity record")
		}
		if s.Type == "ed25519" {
			if s.Key == "" || s.Length != 0 || s.Encoding != "" || s.PublicSecret == s.Name || len(validation.IsDNS1123Subdomain(s.PublicSecret)) != 0 || len(validation.IsConfigMapKey(s.PublicKey)) != 0 || seen[s.PublicSecret] {
				return fmt.Errorf("invalid Ed25519 Secret references for %s", s.Name)
			}
			seen[s.PublicSecret] = true
		} else if s.PublicSecret != "" || s.PublicKey != "" {
			return fmt.Errorf("public Secret requires an Ed25519 key pair")
		}
		keys := generatedSecretKeys(s)
		keySeen := map[string]bool{}
		for _, key := range keys {
			if len(validation.IsConfigMapKey(key)) != 0 || keySeen[key] {
				return fmt.Errorf("invalid or duplicated key in generated Secret %q", s.Name)
			}
			keySeen[key] = true
		}
		seen[s.Name] = true
	}
	return nil
}

func generatedSecretKeys(spec Spec) []string {
	if spec.Key != "" {
		return []string{spec.Key}
	}
	return spec.Keys
}

func ensureAddonSecrets(ctx context.Context, core coreclient.CoreV1Interface, apps appsclient.AppsV1Interface, addon *Config) error {
	if err := validateGeneratedSecrets(addon); err != nil {
		return err
	}
	ns := addon.Namespace
	_, err := core.Namespaces().Get(ctx, ns, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = core.Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}, metav1.CreateOptions{})
		if apierrors.IsAlreadyExists(err) {
			err = nil
		}
	}
	if err != nil {
		return fmt.Errorf("prepare namespace %s: %w", ns, err)
	}
	for _, spec := range addon.GeneratedSecrets {
		workloadExists := false
		var annotations map[string]string
		if spec.StatefulSet != "" {
			sts, err := apps.StatefulSets(ns).Get(ctx, spec.StatefulSet, metav1.GetOptions{})
			if err != nil && !apierrors.IsNotFound(err) {
				return fmt.Errorf("check StatefulSet %s: %w", spec.StatefulSet, err)
			}
			if err == nil {
				workloadExists, annotations = true, sts.Annotations
			}
		} else {
			deployment, err := apps.Deployments(ns).Get(ctx, spec.Deployment, metav1.GetOptions{})
			if err != nil && !apierrors.IsNotFound(err) {
				return fmt.Errorf("check Deployment %s: %w", spec.Deployment, err)
			}
			if err == nil {
				workloadExists, annotations = true, deployment.Annotations
			}
		}
		if workloadExists && (annotations["meta.helm.sh/release-name"] != addon.Name || annotations["meta.helm.sh/release-namespace"] != ns) {
			return fmt.Errorf("workload belongs to a different release")
		}
		var pvc *corev1.PersistentVolumeClaim
		if spec.PVC != "" {
			pvc, err = core.PersistentVolumeClaims(ns).Get(ctx, spec.PVC, metav1.GetOptions{})
			if apierrors.IsNotFound(err) {
				pvc = nil
			} else if err != nil {
				return fmt.Errorf("check PVC %s: %w", spec.PVC, err)
			}
		}
		// Helm may have created this release's PVC before its workload failed.
		// Reuse the existing credentials when continuing that installation.
		if pvc != nil && !workloadExists && (pvc.Annotations["meta.helm.sh/release-name"] != addon.Name || pvc.Annotations["meta.helm.sh/release-namespace"] != ns) {
			return fmt.Errorf("PVC %s exists without its workload and belongs to a different release", spec.PVC)
		}
		if spec.Type == "ed25519" {
			if err := checkGeneratedIdentity(ctx, core, ns, spec); err != nil {
				return err
			}
			if err := ensureGeneratedKeyPair(ctx, core, ns, spec, workloadExists || pvc != nil); err != nil {
				return err
			}
			if err := recordGeneratedIdentity(ctx, core, ns, spec); err != nil {
				return err
			}
			continue
		}
		if err := checkGeneratedIdentity(ctx, core, ns, spec); err != nil {
			return err
		}
		secret, err := core.Secrets(ns).Get(ctx, spec.Name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			secret = nil
		} else if err != nil {
			return fmt.Errorf("check Secret %s: %w", spec.Name, err)
		}
		keys := generatedSecretKeys(spec)
		if secret != nil {
			if err := checkGeneratedSecretData(spec, secret.Data); err != nil {
				return err
			}
			if err := recordGeneratedIdentity(ctx, core, ns, spec); err != nil {
				return err
			}
			continue
		}
		if workloadExists || pvc != nil {
			return fmt.Errorf("Secret %s is missing for existing workload or PVC; refusing credential regeneration", spec.Name)
		}
		data := map[string][]byte{}
		for _, key := range keys {
			if spec.Length != 0 {
				random := make([]byte, spec.Length)
				if _, err := rand.Read(random); err != nil {
					return fmt.Errorf("generate addon credential: %w", err)
				}
				if spec.Encoding == "raw" {
					data[key] = random
				} else {
					data[key] = []byte(base64.RawURLEncoding.EncodeToString(random)[:spec.Length])
				}
				continue
			}
			random := make([]byte, 16)
			if _, err := rand.Read(random); err != nil {
				return fmt.Errorf("generate addon credential: %w", err)
			}
			// A letter prefix keeps tokens valid in unquoted configuration formats.
			data[key] = []byte("n" + hex.EncodeToString(random))
		}
		_, err = core.Secrets(ns).Create(ctx, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: spec.Name}, Type: corev1.SecretTypeOpaque, Data: data}, metav1.CreateOptions{})
		if apierrors.IsAlreadyExists(err) {
			// Never replace a credential created by a concurrent installation.
			existing, getErr := core.Secrets(ns).Get(ctx, spec.Name, metav1.GetOptions{})
			if getErr != nil {
				return fmt.Errorf("concurrently created Secret %s is unavailable or incomplete", spec.Name)
			}
			if err := checkGeneratedSecretData(spec, existing.Data); err != nil {
				return err
			}
			if err := recordGeneratedIdentity(ctx, core, ns, spec); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return fmt.Errorf("create Secret %s: %w", spec.Name, err)
		}
		if err := recordGeneratedIdentity(ctx, core, ns, spec); err != nil {
			return err
		}
	}
	return nil
}

func checkGeneratedSecretData(spec Spec, data map[string][]byte) error {
	for _, key := range generatedSecretKeys(spec) {
		if len(data[key]) == 0 {
			return fmt.Errorf("Secret %s is missing required key %s", spec.Name, key)
		}
		if spec.Length != 0 && len(data[key]) != spec.Length {
			return fmt.Errorf("Secret %s key %s must contain exactly %d bytes; refusing credential replacement", spec.Name, key, spec.Length)
		}
	}
	return nil
}
