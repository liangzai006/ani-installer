/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package kata

import (
	"fmt"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallKata struct{ common.KubeAction }

func (a *InstallKata) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/kata-deploy")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	runner := anishared.NewLocalRunner(rt)
	for _, command := range []string{
		"helm upgrade --install ani-kata " + chart + " --namespace kube-system" + options + " --no-hooks --wait --timeout 30m",
	} {
		if _, err := runner.Cmd(command, true); err != nil {
			return fmt.Errorf("install Kata: %w", err)
		}
	}
	return nil
}
