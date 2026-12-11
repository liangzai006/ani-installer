/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package rustfs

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
	m.Name, m.Desc = "ANIRustFSModule", "Prepare identity and install RustFS"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "PrepareANIRustFSCredential", Desc: "Prepare RustFS root credential", Action: new(PrepareRustFSCredential)},
		&task.LocalTask{Name: "InstallANIRustFS", Desc: "Install RustFS certificate and service", Action: new(InstallRustFS), Timeout: 30 * time.Minute},
	}
}
