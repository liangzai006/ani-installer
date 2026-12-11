/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package llmisvc

import (
	"fmt"
	"strings"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallLLMInferenceCRDs struct{ common.KubeAction }

func (a *InstallLLMInferenceCRDs) Execute(rt connector.Runtime) (result error) {
	crds := []string{"llminferenceserviceconfigs.serving.kserve.io", "llminferenceservices.serving.kserve.io", "inferencemodels.inference.networking.x-k8s.io", "inferencepools.inference.networking.x-k8s.io"}

	chart := anishared.MaterialPath(rt, "ani/charts/llmisvc-crd")
	runner := anishared.NewLocalRunner(rt)
	if _, err := runner.Cmd("helm upgrade --install llmisvc-crd "+chart+" --namespace kserve --create-namespace --wait --timeout 15m", true); err != nil {
		return fmt.Errorf("install llmisvc-crd: %w", err)
	}
	resources := make([]string, 0, len(crds))
	for _, name := range crds {
		resources = append(resources, "customresourcedefinition/"+name)
	}
	if _, err := runner.Cmd("kubectl wait --for=condition=Established --timeout=300s "+strings.Join(resources, " "), true); err != nil {
		return fmt.Errorf("wait for llmisvc-crd: %w", err)
	}
	return nil
}
