/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package sessiongateway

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
	m.Name, m.Desc = "ANISessionGatewayModule", "Install ANI session gateway"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "InstallANISessionGateway", Action: new(InstallNativeSessionGateway), Timeout: 20 * time.Minute},
	}
}
