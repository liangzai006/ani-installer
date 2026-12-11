/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package accelerator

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
	m.Name, m.Desc = "ANIBusinessService-accelerator", "Install ANI accelerator"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "InstallANIService-accelerator", Action: new(InstallAccelerator), Timeout: 30 * time.Minute},
	}
}

type SecretsModule struct {
	common.KubeModule
	Skip bool
}

func (m *SecretsModule) IsSkip() bool { return m.Skip }
func (m *SecretsModule) Init() {
	m.Name, m.Desc = "ANIAcceleratorSecretsModule", "Prepare ANI accelerator identity"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "PrepareANIAcceleratorIdentity", Action: new(PrepareAcceleratorSecrets), Timeout: 3 * time.Minute},
	}
}
