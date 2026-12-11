/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package kb

import (
	"time"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/task"
)

type Module struct{ common.KubeModule }

func (m *Module) Init() {
	m.Name, m.Desc = "ANIKnowledgeBase", "Install ANI knowledge base"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "PrepareKBStorage", Action: new(PrepareKBStorage), Timeout: 15 * time.Minute},
		&task.LocalTask{Name: "InstallKB", Action: new(InstallKB), Timeout: 25 * time.Minute},
	}
}
