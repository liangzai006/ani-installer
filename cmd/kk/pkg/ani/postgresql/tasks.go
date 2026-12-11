/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package postgresql

import (
	"fmt"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallPg struct{ common.KubeAction }

func (a *InstallPg) Execute(runtime connector.Runtime) error {
	chart := anishared.MaterialPath(runtime, "ani/charts/ani-postgresql")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	runner := anishared.NewLocalRunner(runtime)
	cmd := "helm upgrade --install ani-postgresql " + chart + " --namespace ani-platform --create-namespace" + options + " --wait --wait-for-jobs --timeout 15m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install ANI PostgreSQL: %w", err)
	}
	return nil
}
