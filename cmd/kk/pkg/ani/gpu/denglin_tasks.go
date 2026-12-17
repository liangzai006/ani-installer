/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package gpu

import (
	"fmt"
	"strings"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallDenglinNMA struct{ common.KubeAction }

func (a *InstallDenglinNMA) Execute(rt connector.Runtime) error {
	runner := anishared.NewLocalRunner(rt)
	out, err := runner.Cmd("helm list -n kube-system --deployed --short --filter '^dl-nma$'", false)
	if err != nil || strings.TrimSpace(out) == "dl-nma" {
		return err
	}
	chart := anishared.MaterialPath(rt, "ani/charts/dl-nma")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	cmd := "helm upgrade --install dl-nma " + chart + " -n kube-system" + options + " --wait --timeout 10m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install Denglin node manager agent: %w", err)
	}
	return nil
}

type InstallDenglinPlugin struct{ common.KubeAction }

func (a *InstallDenglinPlugin) Execute(rt connector.Runtime) error {
	runner := anishared.NewLocalRunner(rt)
	out, err := runner.Cmd("helm list -n kube-system --deployed --short --filter '^dl-device-plugin$'", false)
	if err != nil || strings.TrimSpace(out) == "dl-device-plugin" {
		return err
	}
	chart := anishared.MaterialPath(rt, "ani/charts/dl-device-plugin")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	cmd := "helm upgrade --install dl-device-plugin " + chart + " -n kube-system" + options + " --wait --timeout 10m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install Denglin device plugin: %w", err)
	}
	return nil
}
