/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package lws

import (
	"fmt"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallLWS struct{ common.KubeAction }

func (a *InstallLWS) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/lws")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	runner := anishared.NewLocalRunner(rt)
	commands := []string{
		"helm upgrade --install lws " + chart + " --namespace lws-system --create-namespace" + options + " --wait --wait-for-jobs --timeout 15m",
		"kubectl wait --for=condition=Established --timeout=300s customresourcedefinition/leaderworkersets.leaderworkerset.x-k8s.io",
		"kubectl wait --for=condition=Ready --timeout=300s -n lws-system certificate/lws-serving-cert certificate/lws-metrics-cert",
	}
	for _, cmd := range commands {
		if _, err := runner.Cmd(cmd, true); err != nil {
			return fmt.Errorf("install LWS: %w", err)
		}
	}
	return nil
}
