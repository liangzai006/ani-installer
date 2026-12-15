/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package model

import (
	"fmt"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallModel struct{ common.KubeAction }

func (a *InstallModel) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/ani-model")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	model := a.KubeConf.Cluster.ANI.Model
	if model.Import.HuggingFaceBaseURL != "" {
		options += anishared.HelmStringOption("import.huggingfaceBaseURL", model.Import.HuggingFaceBaseURL)
	}
	if model.Import.ModelScopeBaseURL != "" {
		options += anishared.HelmStringOption("import.modelscopeBaseURL", model.Import.ModelScopeBaseURL)
	}
	runner := anishared.NewLocalRunner(rt)

	cmd := "helm upgrade --install ani-model " + chart + " --namespace ani-system" + options + " --timeout 20m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install ANI model: %w", err)
	}
	if _, err := runner.Cmd("kubectl wait --for=condition=Ready --timeout=600s -n ani-system certificate/ani-model-server-tls certificate/model-inference-mtls", true); err != nil {
		return fmt.Errorf("wait for ANI model certificates: %w", err)
	}
	return nil
}
