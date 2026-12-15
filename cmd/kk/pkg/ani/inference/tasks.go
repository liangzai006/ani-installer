/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package inference

import (
	"fmt"
	"strings"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallInference struct {
	common.KubeAction
	RuntimeValues func(connector.Runtime, map[string]interface{}) error
}

func (a *InstallInference) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/ani-inference")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	values := map[string]interface{}{}
	if mounts := a.KubeConf.Cluster.ANI.Inference.HostPathMounts; mounts != nil {
		anishared.SetClusterValue(values, mounts, "hostPathMounts")
	}
	identity := anishared.CachedClusterIdentity(a.PipelineCache)
	if identity != nil {
		anishared.SetClusterValue(values, identity.ClusterID, "accelerator", "clusterID")
		anishared.SetClusterValue(values, identity.ClusterID, "inferenceRuntime", "clusterID")
	}
	if gateway := strings.TrimRight(a.KubeConf.Cluster.ANI.Inference.Gateway.PublicBaseURL, "/"); gateway != "" {
		anishared.SetClusterValue(values, gateway, "higress", "publicBaseURL")
	}

	prepare := a.RuntimeValues
	if prepare == nil {
		prepare = PrepareInferenceRuntimeValues
	}
	if err := prepare(rt, values); err != nil {
		return err
	}

	overrides, err := anishared.HelmOverrideOptions(values)
	if err != nil {
		return err
	}
	options += overrides
	runner := anishared.NewLocalRunner(rt)

	// Helm installs CRDs only once; apply the current schema before upgrades too.
	if _, err := runner.Cmd("kubectl apply --server-side --force-conflicts -f "+anishared.ShellQuote(chart+"/crds"), true); err != nil {
		return fmt.Errorf("apply ANI inference CRDs: %w", err)
	}
	cmd := "helm upgrade --install ani-inference " + chart + " --namespace ani-system" + options + " --timeout 20m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install ANI inference: %w", err)
	}
	return nil
}
