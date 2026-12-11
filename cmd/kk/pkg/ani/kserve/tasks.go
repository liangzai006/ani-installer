/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package kserve

import (
	"fmt"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallKServe struct{ common.KubeAction }

func (a *InstallKServe) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/kserve")

	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	runner := anishared.NewLocalRunner(rt)
	if _, err := runner.Cmd("helm upgrade --install kserve "+chart+" --namespace kserve --create-namespace"+options+" --wait --wait-for-jobs --timeout 15m", true); err != nil {
		return fmt.Errorf("install kserve: %w", err)
	}
	cert := "serving-cert"

	if _, err := runner.Cmd("kubectl wait --for=condition=Ready --timeout=300s -n kserve certificate/"+cert, true); err != nil {
		return fmt.Errorf("wait for kserve: %w", err)
	}
	return nil
}
