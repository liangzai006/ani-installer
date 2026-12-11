/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package metrics

import (
	"time"

	aniaccelerator "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/accelerator"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/task"
)

type Module struct {
	common.KubeModule
	Skip bool
}

func (m *Module) IsSkip() bool { return m.Skip }
func (m *Module) Init() {
	m.Name, m.Desc = "ANIMetricsModule", "Install ANI metrics"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "LoadANIClusterIdentity", Action: new(aniaccelerator.LoadAcceleratorClusterIdentity), Timeout: time.Minute},
		&task.LocalTask{Name: "InstallANIObservability-metrics", Action: new(InstallMetrics), Timeout: 35 * time.Minute},
	}
}
