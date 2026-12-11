/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package kubevirt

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
	m.Name, m.Desc = "ANIKubeVirtModule", "Install kubevirt"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "Install-kubevirt-operator", Desc: "Install kubevirt-operator", Action: new(InstallKubeVirtOperator), Timeout: 35 * time.Minute},
		&task.LocalTask{Name: "Install-kubevirt", Desc: "Install kubevirt", Action: new(InstallKubeVirt), Timeout: 35 * time.Minute},
	}
}
