/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package inference

import (
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/businesssecrets"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type PrepareInferenceSecrets struct{ common.KubeAction }

func (a *PrepareInferenceSecrets) Execute(rt connector.Runtime) error {
	config := businesssecrets.Config{Name: "ani-inference", Namespace: "ani-system"}

	config.GeneratedSecrets = []businesssecrets.Spec{
		{Name: "ani-inference-access-key-encryption", Key: "key", Length: 32, Encoding: "raw", RetainIdentity: true, Deployment: "ani-inference-service"},
	}

	return businesssecrets.Prepare(rt, config)
}
