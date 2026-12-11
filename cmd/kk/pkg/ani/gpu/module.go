/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package gpu

import (
	"time"

	anivolcano "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/volcano"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/task"
)

type Module struct {
	common.KubeModule
	Reconcile  bool
	RemoveNode bool
}

func (m *Module) Init() {
	m.Name = "ANIAcceleratorGPUPlugin"
	m.Desc = "Install Volcano GPU device plugin"
	m.Tasks = nil
	if m.Reconcile {
		m.Name, m.Desc = "ANIReconcileGPUPlugin", "Update GPU configuration after a node change"
		if !m.RemoveNode {
			m.Tasks = append(m.Tasks, &task.LocalTask{
				Name: "EnableANIVolcanoGPU", Action: &anivolcano.InstallVolcano{ReconcileGPU: true}, Timeout: 20 * time.Minute,
			})
		}
	}

	install := &task.LocalTask{
		Name:    "InstallANIGPUPlugin",
		Action:  &InstallGPUPlugin{Reconcile: m.Reconcile, RemoveNode: m.RemoveNode},
		Timeout: 15 * time.Minute,
	}

	m.Tasks = append(m.Tasks, install)
}
