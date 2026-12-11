/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package llmisvc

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
	m.Name, m.Desc = "ANILLMInferenceModule", "Install LLM inference controller"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "InstallANILLMInference", Desc: "Install LLM inference controller", Action: new(InstallLLMInference), Timeout: 25 * time.Minute},
	}
}

type CRDsModule struct {
	common.KubeModule
	Skip bool
}

func (m *CRDsModule) IsSkip() bool { return m.Skip }
func (m *CRDsModule) Init() {
	m.Name, m.Desc = "ANILLMInferenceCRDsModule", "Install LLM inference CRDs"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "InstallANILLMInferenceCRDs", Desc: "Install LLM inference CRDs", Action: new(InstallLLMInferenceCRDs), Timeout: 20 * time.Minute},
	}
}
