/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package sessiongateway

import (
	"fmt"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallNativeSessionGateway struct{ common.KubeAction }

func (a *InstallNativeSessionGateway) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/ani-session-gateway")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	options += anishared.HelmStringOption("dnsAddress", a.KubeConf.Cluster.ClusterDNS())
	if identity := anishared.CachedClusterIdentity(a.PipelineCache); identity != nil {
		options += anishared.HelmStringOption("clusterID", identity.ClusterID)
	}
	public := a.KubeConf.Cluster.ANI.Public
	if public.ConsoleURL != "" {
		options += anishared.HelmStringOption("consoleOrigin", public.ConsoleURL)
	}
	if public.SessionWebSocketURL != "" {
		options += anishared.HelmStringOption("publicWebSocketURL", public.SessionWebSocketURL)
	}
	runner := anishared.NewLocalRunner(rt)
	// Resource and Governance may still be starting; do not block the install sequence.
	cmd := "helm upgrade --install ani-session-gateway " + chart + " --namespace ani-system" + options + " --timeout 15m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install session gateway: %w", err)
	}
	return nil
}
