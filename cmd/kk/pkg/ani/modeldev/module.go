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
		&task.LocalTask{Name: "PrepareModelDevImages", Desc: "Push ModelDev images to Harbor", Action: new(PrepareModelDevImages), Timeout: 50 * time.Minute},
		&task.LocalTask{Name: "RegisterModelDevImages", Desc: "Register ModelDev images with Resource", Action: new(RegisterModelDevImages), Timeout: 30 * time.Minute},
		&task.LocalTask{Name: "InstallModelDevStorage", Desc: "Prepare ModelDev object storage", Action: new(PrepareModelDevStorage), Timeout: 20 * time.Minute},
		&task.LocalTask{Name: "PrepareModelDevRuntime", Desc: "Prepare ModelDev runtime configuration", Action: new(PrepareModelDevRuntime), Timeout: 20 * time.Minute},
		&task.LocalTask{Name: "PrepareModelDevPolicies", Desc: "Apply ModelDev policies", Action: new(PrepareModelDevPolicies), Timeout: 10 * time.Minute},
		&task.LocalTask{Name: "CompileModelDevPipelines", Desc: "Compile ModelDev pipelines in a Kubernetes Job", Action: new(CompileModelDevPipelines), Timeout: 20 * time.Minute},
		&task.LocalTask{Name: "PrepareModelDevMaterials", Desc: "Publish ModelDev execution materials", Action: new(PrepareModelDevMaterials), Timeout: 10 * time.Minute},
		&task.LocalTask{Name: "InstallModelDevWebhook", Desc: "Install ModelDev Webhook", Action: new(InstallModelDevWebhook), Timeout: 25 * time.Minute},
		&task.LocalTask{Name: "PrepareModelDevPlatform", Desc: "Prepare ModelDev platform configuration", Action: new(PrepareModelDevPlatform), Timeout: 10 * time.Minute},
		&task.LocalTask{Name: "InstallANIModelDev", Desc: "Install ANI ModelDev", Action: new(InstallModelDev), Timeout: 35 * time.Minute},
	}
}
