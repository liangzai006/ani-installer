/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package gpu

import (
	"strings"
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
	m.Desc = "Install GPU discovery and device plugins"
	m.Tasks = nil
	var nvidia, hygon, denglin bool
	for _, host := range m.KubeConf.Cluster.Hosts {
		if m.RemoveNode && host.Name != m.KubeConf.Arg.NodeName {
			continue
		}
		switch strings.ToLower(host.GPU) {
		case common.Nvidia:
			nvidia = true
		case common.Hygon:
			hygon = true
		case common.Denglin:
			denglin = true
		}
	}
	if m.Reconcile {
		m.Name, m.Desc = "ANIReconcileGPUPlugin", "Update GPU configuration after a node change"
		if nvidia && !m.RemoveNode {
			m.Tasks = append(m.Tasks, &task.LocalTask{
				Name: "EnableANIVolcanoGPU", Action: &anivolcano.InstallVolcano{ReconcileGPU: true}, Timeout: 20 * time.Minute,
			})
		}
	}

	// A removed node's GPU field may already be missing from the Config.
	if nvidia || (m.RemoveNode && !hygon && !denglin) {
		m.Tasks = append(m.Tasks, &task.LocalTask{
			Name:    "InstallANIGPUPlugin",
			Action:  &InstallGPUPlugin{RemoveNode: m.RemoveNode},
			Timeout: 15 * time.Minute,
		})
	}

	if hygon && !m.RemoveNode {
		m.Tasks = append(m.Tasks,
			&task.LocalTask{Name: "InstallANIHCULabelNode", Action: new(InstallHCULabelNode), Timeout: 15 * time.Minute},
			&task.LocalTask{Name: "InstallANIHCUPlugin", Action: new(InstallHCUPlugin), Timeout: 15 * time.Minute},
		)
	}

	if denglin && !m.RemoveNode {
		m.Tasks = append(m.Tasks,
			&task.LocalTask{Name: "InstallANIDenglinNMA", Action: new(InstallDenglinNMA), Timeout: 15 * time.Minute},
			&task.LocalTask{Name: "InstallANIDenglinPlugin", Action: new(InstallDenglinPlugin), Timeout: 15 * time.Minute},
		)
	}
}
