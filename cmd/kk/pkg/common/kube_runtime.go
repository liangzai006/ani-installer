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

package common

import (
	"fmt"
	"io"

	kubekeyapiv1alpha2 "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type KubeRuntime struct {
	connector.BaseRuntime
	ClusterName string
	Cluster     *kubekeyapiv1alpha2.ClusterSpec
	Kubeconfig  string
	Arg         Argument
	// InstallOutput receives printable output from hosts and the current installation module.
	InstallOutput io.Writer
}

type Argument struct {
	NodeName            string
	FilePath            string
	KubernetesVersion   string
	Debug               bool
	IgnoreErr           bool
	SkipInstallAddons   bool
	EnabledAddons       []string
	SkipPullImages      bool
	SkipPushImages      bool
	SecurityEnhancement bool
	DeployLocalStorage  *bool
	StorageMode         string
	DownloadCommand     func(path, url string) string
	SkipConfirmCheck    bool
	ContainerManager    string
	FromCluster         bool
	KubeConfig          string
	Artifact            string
	ImageTransport      string
	InstallPackages     bool
	ImagesDir           string
	Namespace           string
	DeleteCRI           bool
	Role                string
	Type                string
	EtcdUpgrade         bool
	WithBuildx          bool
	OnlyEtcd            bool
	SkipEtcd            bool
}

func NewKubeRuntime(flag string, arg Argument) (*KubeRuntime, error) {
	loader := NewLoader(flag, arg)
	cluster, err := loader.Load()
	if err != nil {
		return nil, err
	}

	base := connector.NewBaseRuntime(cluster.Name, connector.NewDialer(), arg.Debug, arg.IgnoreErr)

	clusterSpec := &cluster.Spec
	defaultCluster, roleGroups := clusterSpec.SetDefaultClusterSpec()
	if defaultCluster.Network.Plugin == KCN && defaultCluster.Kubernetes.Type != Kubernetes {
		return nil, fmt.Errorf("KCN currently supports only the Kubernetes cluster type")
	}
	if defaultCluster.Network.Plugin == KCN && defaultCluster.Network.KCN.EnableKCNGateway() && arg.IgnoreErr {
		return nil, fmt.Errorf("KCN Gateway cannot be combined with --ignore-err")
	}
	if arg.StorageMode == "ceph" {
		if defaultCluster.Kubernetes.Type != Kubernetes {
			return nil, fmt.Errorf("Ceph installation currently supports only the Kubernetes cluster type")
		}
		if arg.IgnoreErr || arg.OnlyEtcd {
			return nil, fmt.Errorf("Ceph installation cannot be combined with --ignore-err or --only-etcd")
		}
		if arg.DeployLocalStorage != nil && *arg.DeployLocalStorage {
			return nil, fmt.Errorf("Ceph and LocalPV cannot both be selected")
		}
	}

	orderedGroups := [][]*kubekeyapiv1alpha2.KubeHost{roleGroups[Master]}
	for role, hosts := range roleGroups {
		if role != Master {
			orderedGroups = append(orderedGroups, hosts)
		}
	}

	hostSet := make(map[string]struct{})
	for _, role := range orderedGroups {
		for _, host := range role {
			if host.IsRole(Master) || host.IsRole(Worker) {
				host.SetRole(K8s)
			}
			if _, ok := hostSet[host.GetName()]; !ok {
				hostSet[host.GetName()] = struct{}{}
				base.AppendHost(host)
				base.AppendRoleMap(host)
			}
		}
	}

	r := &KubeRuntime{
		Cluster:     defaultCluster,
		ClusterName: cluster.Name,
		Arg:         arg,
	}
	r.BaseRuntime = base

	return r, nil
}

// Copy is used to create a copy for Runtime.
func (k *KubeRuntime) Copy() connector.Runtime {
	runtime := *k
	return &runtime
}

func (k *KubeRuntime) SetRunner(r *connector.Runner) {
	if r != nil {
		r.InstallOutput = k.InstallOutput
	}
	k.BaseRuntime.SetRunner(r)
}
