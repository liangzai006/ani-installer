/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package llmisvc

import (
	"fmt"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallLLMInference struct{ common.KubeAction }

func (a *InstallLLMInference) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/llmisvc-resources")

	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	runner := anishared.NewLocalRunner(rt)
	if _, err := runner.Cmd("helm upgrade --install llmisvc "+chart+" --namespace kserve --create-namespace"+options+" --wait --wait-for-jobs --timeout 15m", true); err != nil {
		return fmt.Errorf("install llmisvc: %w", err)
	}
	cert := "llmisvc-serving-cert"

	if _, err := runner.Cmd("kubectl wait --for=condition=Ready --timeout=300s -n kserve certificate/"+cert, true); err != nil {
		return fmt.Errorf("wait for llmisvc: %w", err)
	}
	return nil
}
