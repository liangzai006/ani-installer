/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package model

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
	m.Name, m.Desc = "ANIBusinessService-model", "Install ANI model"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "InstallANIModelStorage", Action: new(PrepareModelStorage), Timeout: 15 * time.Minute},
		&task.LocalTask{Name: "InstallANIService-model", Action: new(InstallModel), Timeout: 30 * time.Minute},
	}
}
