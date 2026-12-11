/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package modeldev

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
	m.Name, m.Desc = "ANIModelDevModule", "Install ANI ModelDev"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "PrepareModelDevImages", Action: new(PrepareModelDevImages), Timeout: 50 * time.Minute},
		&task.LocalTask{Name: "RegisterModelDevImages", Action: new(RegisterModelDevImages), Timeout: 30 * time.Minute},
		&task.LocalTask{Name: "InstallModelDevStorage", Action: new(PrepareModelDevStorage), Timeout: 20 * time.Minute},
		&task.LocalTask{Name: "PrepareModelDevRuntime", Action: new(PrepareModelDevRuntime), Timeout: 20 * time.Minute},
		&task.LocalTask{Name: "PrepareModelDevPolicies", Action: new(PrepareModelDevPolicies), Timeout: 10 * time.Minute},
		&task.LocalTask{Name: "CompileModelDevPipelines", Action: new(CompileModelDevPipelines), Timeout: 20 * time.Minute},
		&task.LocalTask{Name: "PrepareModelDevMaterials", Action: new(PrepareModelDevMaterials), Timeout: 10 * time.Minute},
		&task.LocalTask{Name: "InstallModelDevWebhook", Action: new(InstallModelDevWebhook), Timeout: 25 * time.Minute},
		&task.LocalTask{Name: "PrepareModelDevPlatform", Action: new(PrepareModelDevPlatform), Timeout: 10 * time.Minute},
		&task.LocalTask{Name: "InstallANIModelDev", Action: new(InstallModelDev), Timeout: 35 * time.Minute},
	}
}
