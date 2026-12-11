/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package fluentbit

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
	m.Name, m.Desc = "ANIFluentBitModule", "Install Fluent Bit"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "InstallANIObservability-fluent-bit", Action: new(InstallFluentBit), Timeout: 35 * time.Minute},
	}
}
