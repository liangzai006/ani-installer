/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package kserve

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
	m.Name, m.Desc = "ANIInferenceControllersModule", "Install KServe"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "InstallANIKServe", Desc: "Install KServe", Action: new(InstallKServe), Timeout: 25 * time.Minute},
	}
}

type CRDsModule struct {
	common.KubeModule
	Skip bool
}

func (m *CRDsModule) IsSkip() bool { return m.Skip }
func (m *CRDsModule) Init() {
	m.Name, m.Desc = "ANIInferenceCRDsModule", "Install KServe CRDs"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "InstallANIKServeCRDs", Desc: "Install KServe CRDs", Action: new(InstallKServeCRDs), Timeout: 20 * time.Minute},
	}
}
