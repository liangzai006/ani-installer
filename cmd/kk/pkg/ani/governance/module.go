/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package governance

import (
	"time"

	aniaccelerator "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/accelerator"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/task"
)

type Module struct {
	common.KubeModule
	Skip bool
}

func (m *Module) IsSkip() bool { return m.Skip }
func (m *Module) Init() {
	m.Name, m.Desc = "ANIBusinessService-governance", "Install ANI governance"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "InstallANIService-governance", Action: new(InstallGovernance), Timeout: 30 * time.Minute},
		&task.LocalTask{Name: "RegisterANIAcceleratorCluster", Action: new(aniaccelerator.RegisterAcceleratorCluster), Timeout: 6 * time.Minute},
	}
}
