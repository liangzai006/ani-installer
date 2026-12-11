/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package shared

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

func AdoptANIConfigMap(rt connector.Runtime, namespace, name, release string) error {
	runner := NewLocalRunner(rt)
	raw, err := runner.Cmd("kubectl -n "+namespace+" get configmap "+name+" --ignore-not-found -o json", false)
	if err != nil {
		return err
	}
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var current struct {
		Metadata struct {
			Annotations map[string]string `json:"annotations"`
			Labels      map[string]string `json:"labels"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal([]byte(raw), &current); err != nil {
		return err
	}
	if owner := current.Metadata.Annotations["meta.helm.sh/release-name"]; owner != "" && owner != release {
		return fmt.Errorf("ConfigMap %s belongs to Helm release %s", name, owner)
	}
	if current.Metadata.Annotations["meta.helm.sh/release-name"] == release && current.Metadata.Annotations["meta.helm.sh/release-namespace"] == namespace && current.Metadata.Labels["app.kubernetes.io/managed-by"] == "Helm" {
		return nil
	}
	for _, command := range []string{
		"kubectl -n " + namespace + " label configmap " + name + " app.kubernetes.io/managed-by=Helm --overwrite",
		"kubectl -n " + namespace + " annotate configmap " + name + " meta.helm.sh/release-name=" + release + " meta.helm.sh/release-namespace=" + namespace + " --overwrite",
	} {
		if _, err := runner.Cmd(command, false); err != nil {
			return err
		}
	}
	return nil
}

func PreparationResult(rt connector.Runtime, namespace, name string) (map[string]string, error) {
	raw, err := NewLocalRunner(rt).Cmd("kubectl -n "+namespace+" get configmap "+name+" -o json", false)
	if err != nil {
		return nil, err
	}
	var result struct {
		Data map[string]string `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return nil, fmt.Errorf("read %s result: %w", name, err)
	}
	return result.Data, nil
}
