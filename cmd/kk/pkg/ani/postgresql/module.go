/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package postgresql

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
	m.Name, m.Desc = "ANIPostgreSQLModule", "Install ANI PostgreSQL"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "InstallANIPostgreSQL", Desc: "Install ANI PostgreSQL", Action: new(InstallPg), Timeout: 20 * time.Minute},
	}
}
