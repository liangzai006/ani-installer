/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package kubevirt

import (
	"fmt"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallKubeVirtOperator struct{ common.KubeAction }

func (a *InstallKubeVirtOperator) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/kubevirt-operator")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}

	runner := anishared.NewLocalRunner(rt)

	cmd := "helm upgrade --install kubevirt-operator " + chart + " --namespace kubevirt --create-namespace" + options + " --wait --timeout 15m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install kubevirt-operator: %w", err)
	}
	if _, err := runner.Cmd("kubectl wait --for=condition=Established --timeout=300s customresourcedefinition/kubevirts.kubevirt.io", true); err != nil {
		return fmt.Errorf("wait for kubevirt-operator: %w", err)
	}
	return nil
}

type InstallKubeVirt struct{ common.KubeAction }

func (a *InstallKubeVirt) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/kubevirt")

	runner := anishared.NewLocalRunner(rt)

	cmd := "helm upgrade --install kubevirt " + chart + " --namespace kubevirt --create-namespace --timeout 15m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install kubevirt: %w", err)
	}
	if _, err := runner.Cmd("kubectl wait --for=condition=Available --timeout=900s -n kubevirt kubevirt/kubevirt", true); err != nil {
		return fmt.Errorf("wait for kubevirt: %w", err)
	}
	return nil
}
