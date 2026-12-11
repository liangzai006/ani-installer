/*
 Copyright 2021 The KubeSphere Authors.

 Licensed under the Apache License, Version 2.0 (the "License");
 you may not use this file except in compliance with the License.
 You may obtain a copy of the License at

     http://www.apache.org/licenses/LICENSE-2.0

 Unless required by applicable law or agreed to in writing, software
 distributed under the License is distributed on an "AS IS" BASIS,
 WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 See the License for the specific language governing permissions and
 limitations under the License.
*/

package network

import (
	"path/filepath"
	"time"

	versionutil "k8s.io/apimachinery/pkg/util/version"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/action"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/logger"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/prepare"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/task"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/util"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/images"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/plugins/network/templates"
)

type DeployNetworkPluginModule struct {
	common.KubeModule
}

func (d *DeployNetworkPluginModule) Init() {
	d.Name = "DeployNetworkPluginModule"
	d.Desc = "Deploy cluster network plugin"

	switch d.KubeConf.Cluster.Network.Plugin {
	case common.Calico:
		d.Tasks = deployCalico(d)
	case common.Flannel:
		d.Tasks = deployFlannel(d)
	case common.Cilium:
		d.Tasks = deployCilium(d)
	case common.Kubeovn:
		d.Tasks = deployKubeOVN(d)
	case common.KCN:
		d.Tasks = deployKCN(d)
	case common.Hybridnet:
		d.Tasks = deployHybridnet(d)
	default:
		return
	}
	if d.KubeConf.Cluster.Network.EnableMultusCNI() {
		if d.KubeConf.Cluster.Network.Plugin == common.KCN {
			d.Tasks = append(d.Tasks, deployKCNMultus(d)...)
		} else {
			d.Tasks = append(d.Tasks, deployMultus(d)...)
		}
	}
	if d.KubeConf.Cluster.Network.Plugin == common.KCN && d.KubeConf.Cluster.Network.KCN.EnableKCNGateway() {
		d.Tasks = append(d.Tasks, deployKCNGateway(d)...)
	}
}

func deployMultus(d *DeployNetworkPluginModule) []task.Interface {
	generateMultus := &task.RemoteTask{
		Name:  "GenerateMultus",
		Desc:  "Generate multus cni",
		Hosts: d.Runtime.GetHostsByRole(common.Master),
		Prepare: &prepare.PrepareCollection{
			new(common.OnlyFirstMaster),
			&OldK8sVersion{Not: true},
		},
		Action: &action.Template{
			Template: templates.Multus,
			Dst:      filepath.Join(common.KubeConfigDir, templates.Multus.Name()),
			Data: util.Data{
				"MultusImage": images.GetImage(d.Runtime, d.KubeConf, "multus").ImageName(),
			},
		},
		Parallel: true,
	}
	deploy := &task.RemoteTask{
		Name:     "DeployMultus",
		Desc:     "Deploy multus",
		Hosts:    d.Runtime.GetHostsByRole(common.Master),
		Prepare:  new(common.OnlyFirstMaster),
		Action:   new(DeployNetworkMultusPlugin),
		Parallel: true,
		Retry:    5,
	}
	return []task.Interface{
		generateMultus,
		deploy,
	}
}

func deployCalico(d *DeployNetworkPluginModule) []task.Interface {
	generateCalicoManifests := &task.RemoteTask{
		Name:  "GenerateCalico",
		Desc:  "Generate calico",
		Hosts: d.Runtime.GetHostsByRole(common.Master),
		Prepare: &prepare.PrepareCollection{
			new(common.OnlyFirstMaster),
			&OldK8sVersion{Not: true},
		},
		Action:   new(GenerateCalicoManifests),
		Parallel: true,
	}

	deploy := &task.RemoteTask{
		Name:     "DeployCalico",
		Desc:     "Deploy calico",
		Hosts:    d.Runtime.GetHostsByRole(common.Master),
		Prepare:  new(common.OnlyFirstMaster),
		Action:   new(DeployNetworkPlugin),
		Parallel: true,
		Retry:    5,
	}

	return []task.Interface{
		generateCalicoManifests,
		deploy,
	}
}

func deployFlannel(d *DeployNetworkPluginModule) []task.Interface {
	generateFlannelPSP := &task.RemoteTask{
		Name:    "GenerateFlannel",
		Desc:    "Generate flannel",
		Hosts:   d.Runtime.GetHostsByRole(common.Master),
		Prepare: new(common.OnlyFirstMaster),
		Action: &action.Template{
			Template: templates.FlannelPSP,
			Dst:      filepath.Join(common.KubeConfigDir, templates.FlannelPSP.Name()),
			Data: util.Data{
				"KubePodsCIDR":       d.KubeConf.Cluster.Network.KubePodsCIDR,
				"FlannelImage":       images.GetImage(d.Runtime, d.KubeConf, "flannel").ImageName(),
				"FlannelPluginImage": images.GetImage(d.Runtime, d.KubeConf, "flannel-cni-plugin").ImageName(),
				"BackendMode":        d.KubeConf.Cluster.Network.Flannel.BackendMode,
			},
		},
		Parallel: true,
	}
	generateFlannelPS := &task.RemoteTask{
		Name:    "GenerateFlannel",
		Desc:    "Generate flannel",
		Hosts:   d.Runtime.GetHostsByRole(common.Master),
		Prepare: new(common.OnlyFirstMaster),
		Action: &action.Template{
			Template: templates.FlannelPS,
			Dst:      filepath.Join(common.KubeConfigDir, templates.FlannelPS.Name()),
			Data: util.Data{
				"KubePodsCIDR":       d.KubeConf.Cluster.Network.KubePodsCIDR,
				"FlannelImage":       images.GetImage(d.Runtime, d.KubeConf, "flannel").ImageName(),
				"FlannelPluginImage": images.GetImage(d.Runtime, d.KubeConf, "flannel-cni-plugin").ImageName(),
				"BackendMode":        d.KubeConf.Cluster.Network.Flannel.BackendMode,
			},
		},
		Parallel: true,
	}

	deploy := &task.RemoteTask{
		Name:     "DeployFlannel",
		Desc:     "Deploy flannel",
		Hosts:    d.Runtime.GetHostsByRole(common.Master),
		Prepare:  new(common.OnlyFirstMaster),
		Action:   new(DeployNetworkPlugin),
		Parallel: true,
		Retry:    5,
	}

	if K8sVersionAtLeast(d.KubeConf.Cluster.Kubernetes.Version, "v1.25.0") {
		return []task.Interface{
			generateFlannelPS,
			deploy,
		}
	} else {
		return []task.Interface{
			generateFlannelPSP,
			deploy,
		}
	}
}

func deployCilium(d *DeployNetworkPluginModule) []task.Interface {

	releaseCiliumChart := &task.LocalTask{
		Name:   "GenerateCiliumChart",
		Desc:   "Generate cilium chart",
		Action: new(ReleaseCiliumChart),
	}

	deploy := &task.LocalTask{
		Name:   "DeployCilium",
		Desc:   "Deploy cilium",
		Action: new(DeployCilium),
		Retry:  5,
	}

	return []task.Interface{
		releaseCiliumChart,
		deploy,
	}
}

func deployKubeOVN(d *DeployNetworkPluginModule) []task.Interface {
	label := &task.RemoteTask{
		Name:     "LabelNode",
		Desc:     "Label node",
		Hosts:    d.Runtime.GetHostsByRole(common.Master),
		Prepare:  new(common.OnlyFirstMaster),
		Action:   new(LabelNode),
		Parallel: true,
	}

	ssl := &task.RemoteTask{
		Name:  "GenerateSSl",
		Desc:  "Generate ssl",
		Hosts: d.Runtime.GetHostsByRole(common.Master),
		Prepare: &prepare.PrepareCollection{
			new(common.OnlyFirstMaster),
			new(EnableSSL),
		},
		Action:   new(GenerateSSL),
		Parallel: true,
	}

	generateKubeOVN := &task.RemoteTask{
		Name:     "GenerateKubeOVN",
		Desc:     "Generate kube-ovn",
		Hosts:    d.Runtime.GetHostsByRole(common.Master),
		Prepare:  new(common.OnlyFirstMaster),
		Action:   new(GenerateKubeOVN),
		Parallel: true,
	}

	deploy := &task.RemoteTask{
		Name:     "DeployKubeOVN",
		Desc:     "Deploy kube-ovn",
		Hosts:    d.Runtime.GetHostsByRole(common.Master),
		Prepare:  new(common.OnlyFirstMaster),
		Action:   new(DeployKubeovnPlugin),
		Parallel: true,
		Retry:    5,
	}

	kubectlKo := &task.RemoteTask{
		Name:  "GenerateKubectlKo",
		Desc:  "Generate kubectl-ko",
		Hosts: d.Runtime.GetHostsByRole(common.Master),
		Action: &action.Template{
			Template: templates.KubectlKo,
			Dst:      filepath.Join(common.BinDir, templates.KubectlKo.Name()),
		},
		Parallel: true,
	}

	chmod := &task.RemoteTask{
		Name:     "ChmodKubectlKo",
		Desc:     "Chmod kubectl-ko",
		Hosts:    d.Runtime.GetHostsByRole(common.Master),
		Action:   new(ChmodKubectlKo),
		Parallel: true,
	}

	return []task.Interface{
		label,
		ssl,
		generateKubeOVN,
		deploy,
		kubectlKo,
		chmod,
	}
}

func deployHybridnet(d *DeployNetworkPluginModule) []task.Interface {

	releaseHybridnetChart := &task.LocalTask{
		Name:   "GenerateHybridnetChart",
		Desc:   "Generate hybridnet chart",
		Action: new(ReleaseHybridnetChart),
	}

	deploy := &task.LocalTask{
		Name:   "DeployHybridnet",
		Desc:   "Deploy hybridnet",
		Action: new(DeployHybridnet),
		Retry:  5,
	}

	return []task.Interface{
		releaseHybridnetChart,
		deploy,
	}
}

func K8sVersionAtLeast(version string, compare string) bool {
	cmp, err := versionutil.MustParseSemantic(version).Compare(compare)
	if err != nil {
		logger.Log.Fatal("unknown kubernetes version")
	}
	// old version
	if cmp == -1 {
		return false
	}
	// new version
	return true
}

type KCNPreflightModule struct{ common.KubeModule }

func (m *KCNPreflightModule) Init() {
	m.Name = "KCNPreflightModule"
	m.Desc = "Check KCN network configuration and node interfaces"
	if m.KubeConf.Cluster.Network.Plugin != common.KCN {
		return
	}
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "ValidateKCNConfig", Desc: "Validate KCN configuration", Action: new(validateKCNAction)},
		&task.RemoteTask{Name: "CheckKCNInterfaces", Desc: "Check KCN node interfaces", Hosts: m.Runtime.GetHostsByRole(common.K8s), Action: new(checkKCNInterfaces), Parallel: true},
	}
}

func deployKCN(d *DeployNetworkPluginModule) []task.Interface {
	return deployKCNForHosts(d, d.Runtime.GetHostsByRole(common.K8s), d.Runtime.GetHostsByRole(common.Master))
}

func deployKCNForHosts(d *DeployNetworkPluginModule, nodes, master []connector.Host) []task.Interface {
	return []task.Interface{
		&task.RemoteTask{Name: "PrepareKCNNodes", Desc: "Prepare KCN reverse path filtering", Hosts: nodes, Action: new(prepareKCNNode), Parallel: true},
		&task.RemoteTask{Name: "GenerateKCNCRDs", Desc: "Generate KCN CRDs", Hosts: master, Prepare: new(common.OnlyFirstMaster), Action: &action.Template{Template: kcnTemplate("kcn-crds.yaml", "kcn/crds.yaml"), Dst: filepath.Join(common.KubeConfigDir, "kcn-crds.yaml")}},
		&task.RemoteTask{Name: "GenerateKCN", Desc: "Generate KCN network resources", Hosts: master, Prepare: new(common.OnlyFirstMaster), Action: &action.Template{Template: kcnTemplate("kcn.yaml", "kcn/install.yaml"), Dst: filepath.Join(common.KubeConfigDir, "kcn.yaml"), Data: kcnValuesForHosts(d.Runtime, d.KubeConf, nodes, master)}},
		&task.RemoteTask{Name: "DeployKCN", Desc: "Deploy KCN primary network", Hosts: master, Prepare: new(common.OnlyFirstMaster), Action: new(deployKCNAction), Timeout: 40 * time.Minute},
		&task.RemoteTask{Name: "CheckKCNNodes", Desc: "Check KCN node configuration", Hosts: nodes, Action: new(checkKCNNode), Parallel: true, Retry: 5, Delay: 5 * time.Second, Timeout: 5 * time.Minute},
	}
}

// KCNReconcileModule runs in the existing add/delete node pipelines.
type KCNReconcileModule struct {
	common.KubeModule
	RemoveNode bool
}

// KCNRemovePreflightModule validates the remaining topology before node removal.
type KCNRemovePreflightModule struct{ common.KubeModule }

func (m *KCNRemovePreflightModule) Init() {
	m.Name = "KCNRemovePreflightModule"
	m.Desc = "Check KCN topology before node removal"
	if m.KubeConf.Cluster.Network.Plugin == common.KCN {
		m.Tasks = []task.Interface{&task.LocalTask{Name: "ValidateKCNRemoval", Desc: "Validate remaining KCN topology", Action: new(validateKCNRemoval)}}
	}
}

func (m *KCNReconcileModule) Init() {
	m.Name = "KCNReconcileModule"
	m.Desc = "Reconcile KCN after a node change"
	if m.KubeConf.Cluster.Network.Plugin != common.KCN {
		return
	}
	d := &DeployNetworkPluginModule{KubeModule: m.KubeModule}
	nodes, masters := m.Runtime.GetHostsByRole(common.K8s), m.Runtime.GetHostsByRole(common.Master)
	if m.RemoveNode {
		nodes = kcnRemainingHosts(nodes, m.KubeConf.Arg.NodeName)
		masters = kcnRemainingHosts(masters, m.KubeConf.Arg.NodeName)
	}
	m.Tasks = deployKCNForHosts(d, nodes, masters)
	if !m.RemoveNode && m.KubeConf.Cluster.Network.EnableMultusCNI() {
		m.Tasks = append(m.Tasks, deployKCNMultus(d)...)
	}
}

func deployKCNGateway(d *DeployNetworkPluginModule) []task.Interface {
	return []task.Interface{
		&task.LocalTask{Name: "DeployKCNGateway", Desc: "Deploy Gateway API and Envoy Gateway", Action: new(deployKCNGatewayAction), Timeout: 30 * time.Minute},
	}
}

func deployKCNMultus(d *DeployNetworkPluginModule) []task.Interface {
	nodes := d.Runtime.GetHostsByRole(common.K8s)
	masters := d.Runtime.GetHostsByRole(common.Master)
	values := util.Data{"Values": map[string]interface{}{"clusterName": d.KubeConf.ClusterName, "image": images.GetImage(d.Runtime, d.KubeConf, "multus-thick").ImageName()}}
	return []task.Interface{
		&task.RemoteTask{Name: "CheckMultusCNI", Desc: "Check primary CNI on each node", Hosts: nodes, Action: new(checkMultusPrimary), Parallel: true},
		&task.RemoteTask{Name: "CheckMultusOwnership", Desc: "Check Multus and NAD ownership", Hosts: masters, Prepare: new(common.OnlyFirstMaster), Action: new(checkMultusOwnership)},
		&task.RemoteTask{Name: "PrepareMultusDirs", Desc: "Prepare Multus node paths", Hosts: nodes, Action: new(prepareMultusDirs), Parallel: true},
		&task.RemoteTask{Name: "GenerateMultusNAD", Desc: "Generate NAD CRD", Hosts: masters, Prepare: new(common.OnlyFirstMaster), Action: &action.Template{Template: multusTemplate("multus-nad.yaml", "multus/nad.yaml"), Dst: filepath.Join(common.KubeConfigDir, "multus-nad.yaml")}},
		&task.RemoteTask{Name: "GenerateMultusThick", Desc: "Generate Multus thick resources", Hosts: masters, Prepare: new(common.OnlyFirstMaster), Action: &action.Template{Template: multusTemplate("multus-thick.yaml", "multus/resources.yaml"), Dst: filepath.Join(common.KubeConfigDir, "multus-thick.yaml"), Data: values}},
		&task.RemoteTask{Name: "DeployMultusThick", Desc: "Deploy Multus thick", Hosts: masters, Prepare: new(common.OnlyFirstMaster), Action: new(deployMultusThick), Timeout: 15 * time.Minute},
		&task.RemoteTask{Name: "VerifyMultusCNI", Desc: "Verify Multus shim on each node", Hosts: nodes, Action: &checkMultusPrimary{requireShim: true}, Parallel: true, Retry: 5, Delay: 5 * time.Second, Timeout: 5 * time.Minute},
	}
}
