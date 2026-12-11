/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package shared

import (
	"strings"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
)

func NvidiaNodeNames(cluster *api.ClusterSpec) []string {
	var names []string
	for _, host := range cluster.Hosts {
		if strings.EqualFold(host.GPU, common.Nvidia) {
			names = append(names, host.Name)
		}
	}
	return names
}
