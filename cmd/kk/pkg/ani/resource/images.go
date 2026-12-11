/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package resource

import (
	"fmt"
	"os"
	"regexp"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/container"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"sigs.k8s.io/yaml"
)

func ReadResourceImageProject(rt connector.Runtime, harborURL ...string) (string, string, error) {
	resourceRaw, err := os.ReadFile(anishared.MaterialPath(rt, "ani/charts/ani-resource/values.yaml"))
	if err != nil {
		return "", "", err
	}
	var resource struct {
		Runtime struct {
			Configuration struct {
				Image struct {
					URL     string `json:"harbor_url"`
					Project string `json:"platform_project"`
				} `json:"image"`
			} `json:"configuration"`
		} `json:"runtime"`
	}
	if err := yaml.Unmarshal(resourceRaw, &resource); err != nil {
		return "", "", err
	}
	if len(harborURL) > 0 && harborURL[0] != "" {
		resource.Runtime.Configuration.Image.URL = harborURL[0]
	}
	_, authority, err := container.RegistryTrustOrigin(resource.Runtime.Configuration.Image.URL)
	if err != nil {
		return "", "", err
	}
	project := resource.Runtime.Configuration.Image.Project
	if !regexp.MustCompile(`^[a-z][a-z0-9-]{1,46}[a-z0-9]$`).MatchString(project) {
		return "", "", fmt.Errorf("invalid Resource platform project")
	}
	return authority, project, nil
}
