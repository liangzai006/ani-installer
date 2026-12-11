/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package kfp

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
	m.Name, m.Desc = "ANIKFPModule", "Install KFP shared services"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "InstallKFPArgo", Action: new(InstallKFPArgo), Timeout: 20 * time.Minute},
		&task.LocalTask{Name: "InstallKFPMySQL", Action: new(InstallKFPMySQL), Timeout: 25 * time.Minute},
		&task.LocalTask{Name: "InstallKFPControlStorage", Action: new(PrepareKFPStorage), Timeout: 20 * time.Minute},
		&task.LocalTask{Name: "InstallKFPBackend", Action: new(InstallKFPBackend), Timeout: 30 * time.Minute},
		&task.LocalTask{Name: "InstallKFPEntry", Action: new(InstallKFPEntry), Timeout: 20 * time.Minute},
	}
}
