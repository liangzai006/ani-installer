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

type InstallHCULabelNode struct{ common.KubeAction }

func (a *InstallHCULabelNode) Execute(rt connector.Runtime) error {
	runner := anishared.NewLocalRunner(rt)
	out, err := runner.Cmd("helm list -n kube-system --deployed --short --filter '^hcu-label-node$'", false)
	if err != nil || strings.TrimSpace(out) == "hcu-label-node" {
		return err
	}
	chart := anishared.MaterialPath(rt, "ani/charts/hcu-label-node")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	cmd := "helm upgrade --install hcu-label-node " + chart + " -n kube-system" + options + " --wait --timeout 10m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install HCU Label Node: %w", err)
	}
	return nil
}

type InstallHCUPlugin struct{ common.KubeAction }

func (a *InstallHCUPlugin) Execute(rt connector.Runtime) error {
	runner := anishared.NewLocalRunner(rt)
	out, err := runner.Cmd("helm list -n kube-system --deployed --short --filter '^k8s-hcu-plugin$'", false)
	if err != nil || strings.TrimSpace(out) == "k8s-hcu-plugin" {
		return err
	}
	chart := anishared.MaterialPath(rt, "ani/charts/k8s-hcu-plugin")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	options += anishared.HelmStringOption("kubernetesClusterDomain", a.KubeConf.Cluster.Kubernetes.DNSDomain)
	cmd := "helm upgrade --install k8s-hcu-plugin " + chart + " -n kube-system" + options + " --wait --timeout 10m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install HCU device plugin: %w", err)
	}
	return nil
}
