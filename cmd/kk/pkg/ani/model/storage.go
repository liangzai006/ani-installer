/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package model

import (
	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type PrepareModelStorage struct{ common.KubeAction }

func (a *PrepareModelStorage) Execute(rt connector.Runtime) error {
	storageChart := anishared.MaterialPath(rt, "ani/charts/ani-s3-bootstrap")
	storageOptions, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	storageOptions += anishared.HelmStringOption("profile", "model")
	storageOptions += anishared.HelmStringOption("installationID", "")
	storageOptions += anishared.HelmStringOption("consoleURL", a.KubeConf.Cluster.ANI.Public.ConsoleURL)
	_, err = anishared.NewLocalRunner(rt).Cmd("helm upgrade --install ani-model-storage "+storageChart+" --namespace ani-system --create-namespace"+storageOptions+" --wait --wait-for-jobs --timeout 15m", true)
	return err
}
