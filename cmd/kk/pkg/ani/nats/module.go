/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package nats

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
	m.Name, m.Desc = "ANINATSModule", "Prepare credentials and install NATS"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "PrepareANINATSCredential", Desc: "Prepare NATS credential", Action: new(PrepareNATSCredential)},
		&task.LocalTask{Name: "InstallANINATS", Desc: "Install ANI NATS", Action: new(InstallNATS), Timeout: 20 * time.Minute},
	}
}
