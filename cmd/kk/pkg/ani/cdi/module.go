/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package cdi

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
	m.Name, m.Desc = "ANICDIModule", "Install cdi"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "Install-cdi-operator", Desc: "Install cdi-operator", Action: new(InstallCDIOperator), Timeout: 35 * time.Minute},
		&task.LocalTask{Name: "Install-cdi", Desc: "Install cdi", Action: new(InstallCDI), Timeout: 35 * time.Minute},
	}
}
