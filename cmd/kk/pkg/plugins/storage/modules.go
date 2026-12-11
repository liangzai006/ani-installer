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

package storage

import (
	"path/filepath"
	"time"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/action"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/prepare"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/task"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/util"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/images"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/plugins/storage/templates"
)

type DeployLocalVolumeModule struct {
	common.KubeModule
	Skip bool
}

func (d *DeployLocalVolumeModule) IsSkip() bool {
	return d.Skip
}

func (d *DeployLocalVolumeModule) Init() {
	d.Name = "DeployStorageClassModule"
	d.Desc = "Deploy cluster storage-class"

	generate := &task.RemoteTask{
		Name:  "GenerateOpenEBSManifest",
		Desc:  "Generate OpenEBS manifest",
		Hosts: d.Runtime.GetHostsByRole(common.Master),
		Prepare: &prepare.PrepareCollection{
			new(common.OnlyFirstMaster),
			new(CheckDefaultStorageClass),
		},
		Action: &action.Template{
			Template: templates.OpenEBS,
			Dst:      filepath.Join(common.KubeAddonsDir, templates.OpenEBS.Name()),
			Data: util.Data{
				"ProvisionerLocalPVImage": images.GetImage(d.Runtime, d.KubeConf, "provisioner-localpv").ImageName(),
				"LinuxUtilsImage":         images.GetImage(d.Runtime, d.KubeConf, "linux-utils").ImageName(),
				"BasePath":                d.KubeConf.Cluster.Storage.OpenEBS.BasePath,
			},
		},
		Parallel: true,
	}

	deploy := &task.RemoteTask{
		Name:  "DeployOpenEBS",
		Desc:  "Deploy OpenEBS as cluster default StorageClass",
		Hosts: d.Runtime.GetHostsByRole(common.Master),
		Prepare: &prepare.PrepareCollection{
			new(common.OnlyFirstMaster),
			new(CheckDefaultStorageClass),
		},
		Action:   new(DeployLocalVolume),
		Parallel: true,
	}

	d.Tasks = []task.Interface{
		generate,
		deploy,
	}
}

// CephInstallModule stages the manifests and runs the ordered storage phase.
type CephInstallModule struct {
	common.KubeModule
	Skip bool
}

func (m *CephInstallModule) IsSkip() bool { return m.Skip }

func (m *CephInstallModule) Init() {
	m.Name = "CephInstallModule"
	m.Desc = "Install Ceph storage"
	masters := m.Runtime.GetHostsByRole(common.Master)
	values := cephTemplateValues(m.KubeConf.Cluster.Storage.Ceph, m.KubeConf.Cluster.Registry)
	m.Tasks = nil
	for _, file := range cephManifests {
		m.Tasks = append(m.Tasks, &task.RemoteTask{
			Name: "GenerateCeph-" + file, Desc: "Generate Ceph " + file,
			Hosts: masters, Prepare: new(common.OnlyFirstMaster),
			Action: &action.Template{Template: cephTemplate(file), Dst: cephManifestPath(file), Data: util.Data(values)},
		})
	}
	m.Tasks = append(m.Tasks, &task.RemoteTask{Name: "DeployCeph", Desc: "Deploy and wait for Ceph storage", Hosts: masters, Prepare: new(common.OnlyFirstMaster), Action: new(deployCeph), Timeout: 70 * time.Minute})
	m.Tasks = append(m.Tasks,
		&task.RemoteTask{Name: "SetCephDefaultStorageClass", Desc: "Apply the requested default storage class policy", Hosts: masters, Prepare: new(common.OnlyFirstMaster), Action: new(setCephDefaultStorageClass)},
	)
}

// CephPreflightModule checks only the explicit storage nodes. It must precede
// any resource that authorizes Rook to initialize a device.
type CephPreflightModule struct {
	common.KubeModule
	Skip bool
}

func (m *CephPreflightModule) IsSkip() bool { return m.Skip }

func (m *CephPreflightModule) Init() {
	m.Name = "CephPreflightModule"
	m.Desc = "Validate Ceph storage configuration and disks"
	wanted := map[string]bool{}
	for _, node := range m.KubeConf.Cluster.Storage.Ceph.Nodes {
		wanted[node.Name] = true
	}
	var hosts []connector.Host
	for _, host := range m.Runtime.GetHostsByRole(common.K8s) {
		if wanted[host.GetName()] {
			hosts = append(hosts, host)
		}
	}
	m.Tasks = []task.Interface{
		&task.LocalTask{Name: "ValidateCephConfig", Desc: "Validate declared Ceph topology", Action: new(validateCephConfigAction)},
		&task.RemoteTask{Name: "ReadCephStorageState", Desc: "Read existing Ceph storage configuration", Hosts: m.Runtime.GetHostsByRole(common.Master), Prepare: new(common.OnlyFirstMaster), Action: new(readCephStorageState)},
		&task.RemoteTask{Name: "CheckCephDisks", Desc: "Check declared Ceph disks", Hosts: hosts, Action: new(checkCephDisks), Parallel: true},
	}
}

// SnapshotModule installs the cluster-level snapshot controller after
// storage is ready and before components which require snapshots.
type SnapshotModule struct {
	common.KubeModule
}

func (m *SnapshotModule) Init() {
	m.Name = "SnapshotModule"
	m.Desc = "Install CSI snapshot controller"
	masters := m.Runtime.GetHostsByRole(common.Master)
	values := util.Data{"Values": map[string]interface{}{"clusterName": m.KubeConf.ClusterName, "image": snapshotImage(m.KubeConf.Cluster.Registry)}}
	m.Tasks = []task.Interface{
		&task.RemoteTask{Name: "CheckSnapshotOwnership", Desc: "Check snapshot resources and storage", Hosts: masters, Prepare: new(common.OnlyFirstMaster), Action: new(checkSnapshotOwnership), Timeout: 10 * time.Minute},
	}
	for _, file := range snapshotManifests {
		if file == "classes.yaml" && m.KubeConf.Arg.StorageMode != "ceph" {
			continue
		}
		m.Tasks = append(m.Tasks, &task.RemoteTask{
			Name: "GenerateSnapshot-" + file, Desc: "Generate snapshot " + file,
			Hosts: masters, Prepare: new(common.OnlyFirstMaster),
			Action: &action.Template{Template: snapshotTemplate(file), Dst: snapshotManifestPath(file), Data: values},
		})
	}
	m.Tasks = append(m.Tasks, &task.RemoteTask{Name: "DeploySnapshotController", Desc: "Deploy and wait for snapshot controller", Hosts: masters, Prepare: new(common.OnlyFirstMaster), Action: new(deploySnapshotController), Timeout: 15 * time.Minute})
}
