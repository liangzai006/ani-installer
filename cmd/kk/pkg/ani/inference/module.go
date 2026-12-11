/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package inference

import (
	"time"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/task"
)

type Module struct {
	common.KubeModule
	Skip bool
}

func (m *Module) IsSkip() bool { return m.Skip }
func (m *Module) Init() {
	m.Name, m.Desc = "ANIBusinessService-inference", "Install ANI inference"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "PrepareANIInferenceNamespace", Action: new(PrepareInferenceNamespace), Timeout: time.Minute},
		&task.LocalTask{Name: "InstallANIService-inference", Action: new(InstallInference), Timeout: 30 * time.Minute},
		&task.LocalTask{Name: "PrepareANIInferenceTenants", Action: new(PrepareInferenceTenants), Timeout: 5 * time.Minute},
	}
}

type SecretsModule struct {
	common.KubeModule
	Skip bool
}

func (m *SecretsModule) IsSkip() bool { return m.Skip }
func (m *SecretsModule) Init() {
	m.Name, m.Desc = "ANIInferenceSecretsModule", "Prepare ANI inference identity"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "PrepareANIInferenceIdentity", Action: new(PrepareInferenceSecrets), Timeout: 3 * time.Minute},
	}
}
