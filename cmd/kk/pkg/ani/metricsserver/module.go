/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package metricsserver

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
	m.Name, m.Desc = "ANIMetricsServerModule", "Prepare kubelet certificates and install metrics-server"
	m.Tasks = []task.Interface{
		&task.RemoteTask{Name: "ReadANIKubeletPublicCertificates", Hosts: m.Runtime.GetHostsByRole(common.K8s), Parallel: true, Action: new(ReadANIKubeletCertificate), Timeout: 5 * time.Minute},
		&task.LocalTask{Name: "PrepareANIKubeletServing", Action: new(PrepareANIKubeletServing), Timeout: 6 * time.Minute},
		&task.LocalTask{Name: "InstallANIMetricsServer", Action: new(InstallMetricsServer), Timeout: 20 * time.Minute},
	}
}

type ReconcileModule struct {
	common.KubeModule
	Skip bool
}

func (m *ReconcileModule) IsSkip() bool { return m.Skip }

func (m *ReconcileModule) Init() {
	m.Name, m.Desc = "ANIReconcileMetricsNodeModule", "Prepare metrics-server trust for joined nodes"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "DetectANIMetricsServer", Action: new(DetectANIMetricsServer), Timeout: time.Minute},
		&task.RemoteTask{Name: "ReadANIKubeletPublicCertificates", Hosts: m.Runtime.GetHostsByRole(common.K8s), Parallel: true, Action: &ReadANIKubeletCertificate{optional: true}, Timeout: 5 * time.Minute},
		&task.LocalTask{Name: "PrepareANIKubeletServing", Action: &PrepareANIKubeletServing{optional: true}, Timeout: 6 * time.Minute},
	}
}
