/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package accelerator

import (
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/businesssecrets"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type PrepareAcceleratorSecrets struct{ common.KubeAction }

func (a *PrepareAcceleratorSecrets) Execute(rt connector.Runtime) error {
	config := businesssecrets.Config{Name: "ani-accelerator", Namespace: "ani-system"}

	config.GeneratedSecrets = []businesssecrets.Spec{
		{Name: "ani-accelerator-cursor", Key: "cursor-key", Length: 48, Encoding: "raw", RetainIdentity: true, Deployment: "ani-accelerator-service"},
	}

	return businesssecrets.Prepare(rt, config)
}
