/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package console

import (
	"fmt"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallConsole struct{ common.KubeAction }

func (a *InstallConsole) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/ani-console")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	runner := anishared.NewLocalRunner(rt)
	cmd := "helm upgrade --install ani-console " + chart + " --namespace ani-system --create-namespace" + options + " --timeout 10m"
	cmd += " --set-string backend.resolver=" + a.KubeConf.Cluster.ClusterDNS()

	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install console: %w", err)
	}
	return nil
}
