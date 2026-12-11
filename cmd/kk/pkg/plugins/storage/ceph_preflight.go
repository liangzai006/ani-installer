/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/

package storage

import (
	"fmt"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)







type validateCephConfigAction struct{ common.KubeAction }

func (a *validateCephConfigAction) Execute(runtime connector.Runtime) error {
	if a.KubeConf.Cluster.Registry.NamespaceOverride != "" {
		return fmt.Errorf("Ceph does not yet support registry.namespaceOverride")
	}
	nodes := map[string]bool{}
	for _, node := range runtime.GetHostsByRole(common.K8s) {
		nodes[node.GetName()] = true
	}
	return validateCephConfig(a.KubeConf.Cluster.Storage.Ceph, nodes)
}
