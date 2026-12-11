/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package kserve

import (
	"fmt"
	"strings"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallKServeCRDs struct{ common.KubeAction }

func (a *InstallKServeCRDs) Execute(rt connector.Runtime) (result error) {
	crds := []string{"clusterservingruntimes.serving.kserve.io", "clusterstoragecontainers.serving.kserve.io", "inferencegraphs.serving.kserve.io", "inferenceservices.serving.kserve.io", "localmodelcaches.serving.kserve.io", "localmodelnodegroups.serving.kserve.io", "localmodelnodes.serving.kserve.io", "servingruntimes.serving.kserve.io", "trainedmodels.serving.kserve.io"}

	chart := anishared.MaterialPath(rt, "ani/charts/kserve-crd")
	runner := anishared.NewLocalRunner(rt)
	if _, err := runner.Cmd("helm upgrade --install kserve-crd "+chart+" --namespace kserve --create-namespace --wait --timeout 15m", true); err != nil {
		return fmt.Errorf("install kserve-crd: %w", err)
	}
	resources := make([]string, 0, len(crds))
	for _, name := range crds {
		resources = append(resources, "customresourcedefinition/"+name)
	}
	if _, err := runner.Cmd("kubectl wait --for=condition=Established --timeout=300s "+strings.Join(resources, " "), true); err != nil {
		return fmt.Errorf("wait for kserve-crd: %w", err)
	}
	return nil
}
