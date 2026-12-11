/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package kata

import (
	"time"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/task"
)

type Module struct {
	common.KubeModule
}

func (m *Module) Init() {
	m.Name, m.Desc = "ANIKataModule", "Install Kata runtime"
	m.Tasks = []task.Interface{&task.LocalTask{Name: "InstallANIKata", Action: new(InstallKata), Timeout: 35 * time.Minute}}
}
