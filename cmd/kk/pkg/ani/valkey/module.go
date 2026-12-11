/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package valkey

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
	m.Name, m.Desc = "ANIValkeyModule", "Install ANI Valkey"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "InstallANIValkey", Desc: "Install ANI Valkey", Action: new(InstallValkey), Timeout: 20 * time.Minute},
	}
}
