/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package notebook

import (
	"fmt"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallNotebook struct{ common.KubeAction }

func (a *InstallNotebook) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/notebook-controller")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	runner := anishared.NewLocalRunner(rt)
	cmd := "helm upgrade --install notebook-controller " + chart + " --namespace notebook-controller-system --create-namespace" + options + " --wait --timeout 15m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install Notebook controller: %w", err)
	}
	return nil
}
