/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package metrics

import (
	"fmt"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallMetrics struct{ common.KubeAction }

func (a *InstallMetrics) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/kube-prometheus-stack")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	if identity := anishared.CachedClusterIdentity(a.PipelineCache); identity != nil {
		options += anishared.HelmStringOption("global.clusterID", identity.ClusterID)
	}
	runner := anishared.NewLocalRunner(rt)
	cmd := "helm upgrade --install ani-metrics " + chart + " --namespace ani-observability --create-namespace" + options + " --wait --wait-for-jobs --timeout 20m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install metrics: %w", err)
	}
	return nil
}
