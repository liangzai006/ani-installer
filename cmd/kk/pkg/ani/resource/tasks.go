/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package resource

import (
	"fmt"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/businessinit"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallResource struct{ common.KubeAction }

func (a *InstallResource) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/ani-resource")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	values := map[string]interface{}{}
	if a.KubeConf.Cluster.ANI.Public.HarborURL != "" {
		anishared.SetClusterValue(values, a.KubeConf.Cluster.ANI.Public.HarborURL, "runtime", "configuration", "image", "harbor_url")
	}

	businessinit.ApplyResourceConfig(values, a.KubeConf.Cluster.ANI)

	if cidrs := a.KubeConf.Cluster.ANI.Resource.VPCCIDRs; len(cidrs) > 0 {
		anishared.SetClusterValue(values, cidrs, "runtime", "configuration", "network", "vpc_cidr_presets")
	}
	storageClass, err := DefaultStorageClass(rt)
	if err != nil {
		return err
	}
	anishared.SetClusterValue(values, storageClass, "runtime", "vm", "Service", "StorageClass")

	identity := anishared.CachedClusterIdentity(a.PipelineCache)
	if identity != nil {
		anishared.SetClusterValue(values, identity.ClusterID, "compute", "clusterID")
		anishared.SetClusterValue(values, identity.InstallationID, "governance", "installationID")
	}

	overrides, err := anishared.HelmOverrideOptions(values)
	if err != nil {
		return err
	}
	options += overrides
	runner := anishared.NewLocalRunner(rt)

	cmd := "helm upgrade --install ani-resource " + chart + " --namespace ani-system" + options + " --timeout 20m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install ANI resource: %w", err)
	}
	if _, err := runner.Cmd("kubectl wait --for=condition=Ready --timeout=600s -n ani-system certificate/ani-resource-server-tls certificate/ani-resource-client-tls", true); err != nil {
		return fmt.Errorf("wait for ANI resource certificates: %w", err)
	}
	return nil
}
