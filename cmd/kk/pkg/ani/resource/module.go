/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package resource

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
	m.Name, m.Desc = "ANIBusinessService-resource", "Install ANI resource"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "PrepareANIResource", Action: new(PrepareResourceService), Timeout: 3 * time.Minute},
		&task.LocalTask{Name: "InstallANIService-resource", Action: new(InstallResource), Timeout: 30 * time.Minute},
	}
}
