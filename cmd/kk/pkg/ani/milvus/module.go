/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package milvus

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
	m.Name, m.Desc = "ANIMilvusModule", "Prepare Milvus object storage and install Milvus"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "InstallANIMilvusStorage", Action: new(PrepareMilvusStorage), Timeout: 35 * time.Minute},
		&task.LocalTask{Name: "InstallANIMilvus", Action: new(InstallMilvus), Timeout: 30 * time.Minute},
	}
}
