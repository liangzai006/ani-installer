/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package trainer

import (
	"fmt"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallTrainer struct{ common.KubeAction }

func (a *InstallTrainer) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/kubeflow-trainer")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	runner := anishared.NewLocalRunner(rt)
	commands := []string{
		"helm upgrade --install kubeflow-trainer " + chart + " --namespace kubeflow-system --create-namespace" + options + " --wait --wait-for-jobs --timeout 15m",
		"kubectl wait --for=condition=Established --timeout=300s customresourcedefinition/trainjobs.trainer.kubeflow.org customresourcedefinition/jobsets.jobset.x-k8s.io",
	}
	for _, cmd := range commands {
		if _, err := runner.Cmd(cmd, true); err != nil {
			return fmt.Errorf("install Trainer: %w", err)
		}
	}
	return nil
}
