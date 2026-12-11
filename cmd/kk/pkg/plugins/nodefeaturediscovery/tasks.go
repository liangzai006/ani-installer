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

	"github.com/pkg/errors"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/plugins/nodefeaturediscovery/templates"
)

type ApplyNodeFeatureDiscoveryManifests struct {
	common.KubeAction
}

func (a *ApplyNodeFeatureDiscoveryManifests) Execute(runtime connector.Runtime) error {
	manifest := filepath.Join(common.KubeAddonsDir, templates.NodeFeatureDiscovery.Name())
	if _, err := runtime.GetRunner().SudoCmd("/usr/local/bin/kubectl apply -f "+manifest, true); err != nil {
		return errors.Wrap(errors.WithStack(err), "apply node-feature-discovery manifests failed")
	}
	return nil
}
