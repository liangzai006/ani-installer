/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package cdi

import (
	"fmt"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallCDIOperator struct{ common.KubeAction }

func (a *InstallCDIOperator) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/cdi-operator")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}

	runner := anishared.NewLocalRunner(rt)
	if _, err := runner.Cmd("kubectl apply --server-side --force-conflicts -f "+anishared.ShellQuote(chart+"/crds"), true); err != nil {
		return fmt.Errorf("apply CDI operator CRDs: %w", err)
	}

	cmd := "helm upgrade --install cdi-operator " + chart + " --namespace cdi --create-namespace" + options + " --wait --timeout 15m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install cdi-operator: %w", err)
	}
	if _, err := runner.Cmd("kubectl wait --for=condition=Established --timeout=300s customresourcedefinition/cdis.cdi.kubevirt.io", true); err != nil {
		return fmt.Errorf("wait for cdi-operator: %w", err)
	}
	return nil
}

type InstallCDI struct{ common.KubeAction }

func (a *InstallCDI) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/cdi")

	runner := anishared.NewLocalRunner(rt)

	cmd := "helm upgrade --install cdi " + chart + " --namespace cdi --create-namespace --timeout 15m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install cdi: %w", err)
	}
	if _, err := runner.Cmd("kubectl wait --for=condition=Available --timeout=900s cdi/cdi", true); err != nil {
		return fmt.Errorf("wait for cdi: %w", err)
	}
	return nil
}
