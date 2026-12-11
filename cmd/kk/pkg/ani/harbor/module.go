/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package harbor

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
	m.Name, m.Desc = "ANIHarborModule", "Install and initialize the ANI business registry"
	nodes := m.Runtime.GetHostsByRole(common.K8s)
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "PrepareHarborSecrets", Action: new(PrepareHarborSecrets), Timeout: 3 * time.Minute},
		&task.LocalTask{Name: "PrepareHarborScanner", Action: new(PrepareANIScanner), Timeout: 45 * time.Minute},
		&task.LocalTask{Name: "InstallHarbor", Action: new(InstallANIHarbor), Timeout: 30 * time.Minute},
		&task.LocalTask{Name: "ReadHarborCA", Action: new(ReadHarborCA), Timeout: time.Minute},
		&task.RemoteTask{Name: "InspectHarborTrust", Hosts: nodes, Parallel: true, Action: new(InspectHarborTrust)},
		&task.RemoteTask{Name: "ApplyHarborTrust", Hosts: nodes, Parallel: false, Action: new(ApplyHarborTrust)},
		&task.LocalTask{Name: "InitializeHarborProjects", Action: new(InitializeANIHarbor), Timeout: 15 * time.Minute},
	}
}

type ReconcileModule struct{ common.KubeModule }

func (m *ReconcileModule) IsSkip() bool { return false }

func (m *ReconcileModule) Init() {
	m.Name, m.Desc = "ReconcileANIHarborTrust", "Configure ANI Harbor trust on joined nodes"
	nodes := m.Runtime.GetHostsByRole(common.K8s)
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "DetectANIHarbor", Action: new(DetectANIHarbor), Timeout: time.Minute},
		&task.LocalTask{Name: "ReadANIHarborCA", Action: &ReadHarborCA{optional: true}, Timeout: time.Minute},
		&task.RemoteTask{Name: "InspectANIHarborTrust", Hosts: nodes, Parallel: true, Action: &InspectHarborTrust{optional: true}},
		&task.RemoteTask{Name: "ApplyANIHarborTrust", Hosts: nodes, Parallel: false, Action: &ApplyHarborTrust{optional: true}},
	}
}
