/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package accelerator

import (
	"fmt"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallAccelerator struct{ common.KubeAction }

func (a *InstallAccelerator) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/ani-accelerator")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	runner := anishared.NewLocalRunner(rt)

	cmd := "helm upgrade --install ani-accelerator " + chart + " --namespace ani-system" + options + " --timeout 20m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install ANI accelerator: %w", err)
	}
	if _, err := runner.Cmd("kubectl wait --for=condition=Ready --timeout=600s -n ani-system certificate/ani-accelerator-server-tls", true); err != nil {
		return fmt.Errorf("wait for ANI accelerator certificates: %w", err)
	}
	return nil
}
