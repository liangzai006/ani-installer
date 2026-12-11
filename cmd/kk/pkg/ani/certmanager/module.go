/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package certmanager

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
	m.Name, m.Desc = "ANICertificateModule", "Install cert-manager and prepare the ANI CA"
	m.Tasks = []task.Interface{&task.LocalTask{
		Name: "InstallANICertificates", Desc: m.Desc,
		Action: new(InstallCertificates), Timeout: 45 * time.Minute,
	}}
}

type PublicationModule struct {
	common.KubeModule
	Skip bool
}

func (m *PublicationModule) IsSkip() bool { return m.Skip }

func (m *PublicationModule) Init() {
	m.Name, m.Desc = "ANIBusinessCertificatesModule", "Prepare ANI business certificates"
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "PublishANIInternalCA", Action: new(PublishANIInternalCA), Timeout: time.Minute},
	}
}
