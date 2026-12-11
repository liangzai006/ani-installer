package confirm

import (
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/task"
)

type UpgradeK8sConfirmModule struct {
	common.KubeModule
}

func (u *UpgradeK8sConfirmModule) Init() {
	u.Name = "UpgradeK8sConfirmModule"
	u.Desc = "Display upgrade Kubernetes confirmation form"

	display := &task.LocalTask{
		Name:   "ConfirmForm",
		Desc:   "Display confirmation form",
		Action: new(UpgradeK8sConfirm),
	}

	u.Tasks = []task.Interface{
		display,
	}
}

type CreateK8sConfirmModule struct {
	common.KubeModule
}

func (u *CreateK8sConfirmModule) Init() {
	u.Name = "CreateK8sConfirmModule"
	u.Desc = "Display create Kubernetes confirmation form"

	display := &task.LocalTask{
		Name:   "ConfirmForm",
		Desc:   "Display confirmation form",
		Action: new(CreateK8sConfirm),
	}

	u.Tasks = []task.Interface{
		display,
	}
}
