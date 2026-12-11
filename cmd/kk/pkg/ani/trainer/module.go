/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package trainer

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
	m.Name, m.Desc = "ANITrainerModule", "Install Trainer and JobSet"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "InstallANITrainer", Desc: "Install Trainer and JobSet", Action: new(InstallTrainer), Timeout: 30 * time.Minute},
	}
}
