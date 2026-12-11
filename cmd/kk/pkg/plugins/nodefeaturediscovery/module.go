/*
 Copyright 2022 The KubeSphere Authors.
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

package nodefeaturediscovery

import (
	"path/filepath"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/action"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/task"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/util"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/images"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/plugins/nodefeaturediscovery/templates"
)

type NodeFeatureDiscoveryModule struct {
	common.KubeModule
}

func (m *NodeFeatureDiscoveryModule) Init() {
	m.Name = "NodeFeatureDiscoveryModule"
	m.Desc = "Install node-feature-discovery"

	if m.KubeConf.Cluster.Kubernetes.EnableNodeFeatureDiscovery() {
		generateManifests := &task.RemoteTask{
			Name:    "GenerateNodeFeatureDiscoveryManifests",
			Desc:    "Generate node-feature-discovery manifests",
			Hosts:   m.Runtime.GetHostsByRole(common.Master),
			Prepare: new(common.OnlyFirstMaster),
			Action: &action.Template{
				Template: templates.NodeFeatureDiscovery,
				Data: util.Data{
					"NodeFeatureDiscoveryImage": images.GetImage(m.Runtime, m.KubeConf, "node-feature-discovery").ImageName(),
				},
				Dst: filepath.Join(common.KubeAddonsDir, templates.NodeFeatureDiscovery.Name()),
			},
			Parallel: false,
		}

		applyManifests := &task.RemoteTask{
			Name:    "ApplyNodeFeatureDiscoveryManifests",
			Desc:    "Apply node-feature-discovery manifests",
			Hosts:   m.Runtime.GetHostsByRole(common.Master),
			Prepare: new(common.OnlyFirstMaster),
			Action:  new(ApplyNodeFeatureDiscoveryManifests),
		}

		m.Tasks = []task.Interface{
			generateManifests,
			applyManifests,
		}
	}
}
