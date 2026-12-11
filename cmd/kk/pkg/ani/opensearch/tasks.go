/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package opensearch

import (
	"encoding/json"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallOpenSearch struct{ common.KubeAction }

func (a *InstallOpenSearch) Execute(rt connector.Runtime) error {
	host := a.KubeConf.Cluster.Registry.PrivateRegistry
	if err := anishared.ValidateRegistry(host); err != nil {
		return err
	}
	options := anishared.HelmStringOption("global.dockerRegistry", host)
	if rewrite := a.KubeConf.Cluster.Registry.NamespaceRewrite; rewrite != nil {
		value, err := json.Marshal(rewrite)
		if err != nil {
			return err
		}
		options += " --set-json " + anishared.ShellQuote("global.namespaceRewrite="+string(value))
	}
	chart := anishared.MaterialPath(rt, "ani/charts/opensearch")
	_, err := anishared.NewLocalRunner(rt).Cmd("helm upgrade --install ani-opensearch-master "+chart+" --namespace ani-observability"+options+" --wait --wait-for-jobs --timeout 30m", true)
	return err
}
