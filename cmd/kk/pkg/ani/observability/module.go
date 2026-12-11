/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package observability

import (
	"time"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/task"
)

type Module struct {
	common.KubeModule
	Skip      bool
	Reconcile bool
}

func (m *Module) IsSkip() bool { return m.Skip }
func (m *Module) Init() {
	m.Name, m.Desc = "ANIObservabilityModule", "Install ANI Observability"
	taskName := "InstallANIObservability-observability"
	if m.Reconcile {
		m.Name, m.Desc = "ANIReconcileObservability", "Update ANI Observability after a node change"
		taskName = "ReconcileANIObservability"
	}
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: taskName, Action: &InstallObservability{Reconcile: m.Reconcile}, Timeout: 35 * time.Minute},
	}
}
