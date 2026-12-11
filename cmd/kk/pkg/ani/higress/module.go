/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package higress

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
	m.Name, m.Desc = "ANIHigressModule", "Install ANI Higress gateway"
	masters := m.Runtime.GetHostsByRole(common.Master)
	m.Tasks = []task.Interface{
		&task.RemoteTask{Name: "ReadHigressRegistryCA", Hosts: masters, Prepare: new(common.OnlyFirstMaster), Action: new(ReadHigressRegistryCA)},
		&task.LocalTask{Name: "PublishHigressRegistryCA", Action: new(PublishHigressRegistryCA)},
		&task.LocalTask{Name: "InstallHigress", Action: new(InstallHigress), Timeout: 30 * time.Minute},
	}
}
