/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package governance

import (
	"fmt"
	"strings"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallGovernance struct{ common.KubeAction }

func (a *InstallGovernance) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/ani-governance")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	values := map[string]interface{}{}
	if grants := a.KubeConf.Cluster.ANI.Inference.HostPathGrants; grants != nil {
		anishared.SetClusterValue(values, grants, "downstream", "inference", "hostPathGrants")
	}
	if gateway := strings.TrimRight(a.KubeConf.Cluster.ANI.Inference.Gateway.PublicBaseURL, "/"); gateway != "" {
		anishared.SetClusterValue(values, gateway+"/v1/completions", "downstream", "inference", "invocationEndpoint")
	}

	resource := a.KubeConf.Cluster.ANI.Resource
	if enabled := resource.Instance.Enabled; enabled != nil {
		anishared.SetClusterValue(values, *enabled, "downstream", "resource", "instanceEnabled")
	}
	if enabled := resource.VM.Enabled; enabled != nil {
		anishared.SetClusterValue(values, *enabled, "downstream", "resource", "vmEnabled")
	}
	public := a.KubeConf.Cluster.ANI.Public
	if public.ConsoleURL != "" {
		anishared.SetClusterValue(values, []string{public.ConsoleURL}, "auth", "consoleOrigins")
	}
	if public.BossURL != "" {
		anishared.SetClusterValue(values, []string{public.BossURL}, "auth", "bossOrigins")
	}

	identity := anishared.CachedClusterIdentity(a.PipelineCache)
	if identity != nil {
		anishared.SetClusterValue(values, identity.ClusterID, "downstream", "resource", "clusterID")
	}

	if err := anishared.AdoptANIConfigMap(rt, "ani-system", "ani-governance-component-log-stream", "ani-governance"); err != nil {
		return err
	}
	overrides, err := anishared.HelmOverrideOptions(values)
	if err != nil {
		return err
	}
	options += overrides
	runner := anishared.NewLocalRunner(rt)

	cmd := "helm upgrade --install ani-governance " + chart + " --namespace ani-system" + options + " --wait --wait-for-jobs --timeout 20m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install ANI governance: %w", err)
	}
	return nil
}
