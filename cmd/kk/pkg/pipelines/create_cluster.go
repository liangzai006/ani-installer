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

package pipelines

import (
	"fmt"

	kubekeyapiv1alpha2 "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	aniaccelerator "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/accelerator"
	aniboss "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/boss"
	anicdi "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/cdi"
	anicertmanager "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/certmanager"
	aniconsole "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/console"
	anifluentbit "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/fluentbit"
	anigovernance "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/governance"
	anigpu "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/gpu"
	aniharbor "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/harbor"
	anihigress "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/higress"
	aniinference "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/inference"
	anikata "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/kata"
	anikb "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/kb"
	anikfp "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/kfp"
	anikserve "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/kserve"
	anikubevirt "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/kubevirt"
	anillmisvc "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/llmisvc"
	anilws "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/lws"
	animetrics "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/metrics"
	animetricsserver "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/metricsserver"
	animilvus "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/milvus"
	animodel "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/model"
	animodeldev "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/modeldev"
	aninats "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/nats"
	aninotebook "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/notebook"
	aniobservability "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/observability"
	aniopensearch "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/opensearch"
	anipostgresql "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/postgresql"
	anipreflight "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/preflight"
	aniresource "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/resource"
	anirustfs "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/rustfs"
	anisessiongateway "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/sessiongateway"
	anitrainer "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/trainer"
	anivalkey "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/valkey"
	anivolcano "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/volcano"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/artifact"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/binaries"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/bootstrap/confirm"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/bootstrap/customscripts"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/bootstrap/os"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/bootstrap/precheck"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/certs"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/container"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/module"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/pipeline"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/etcd"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/filesystem"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/images"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/kubernetes"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/loadbalancer"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/plugins/dns"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/plugins/network"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/plugins/nodefeaturediscovery"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/plugins/storage"
)

func NewCreateClusterPipeline(runtime *common.KubeRuntime) error {
	noArtifact := runtime.Arg.Artifact == ""
	skipPushImages := runtime.Arg.SkipPushImages || noArtifact || (!noArtifact && runtime.Cluster.Registry.PrivateRegistry == "")
	useCeph := runtime.Arg.StorageMode == "ceph"
	explicitLocal := runtime.Arg.DeployLocalStorage != nil && *runtime.Arg.DeployLocalStorage
	m := []module.Module{
		&precheck.GreetingsModule{},
		&storage.CephPreflightModule{Skip: !useCeph},
		&network.KCNPreflightModule{},
		&customscripts.CustomScriptsModule{Phase: "PreInstall", Scripts: runtime.Cluster.System.PreInstall},
		&precheck.NodePreCheckModule{},
		&confirm.InstallConfirmModule{},
		&artifact.UnArchiveModule{Skip: noArtifact},
		&anipreflight.Module{},
		&os.RepositoryModule{Skip: noArtifact || !runtime.Arg.InstallPackages},
		&binaries.NodeBinariesModule{},
		&os.ConfigureOSModule{Skip: runtime.Cluster.System.SkipConfigureOS},
		&kubernetes.StatusModule{},
		&container.InstallContainerModule{},
		&container.InstallCriDockerdModule{Skip: runtime.Cluster.Kubernetes.ContainerManager != "docker"},
		&images.CopyImagesToRegistryModule{Skip: skipPushImages},
		&images.PullModule{Skip: runtime.Arg.SkipPullImages},
		&etcd.PreCheckModule{Skip: runtime.Cluster.Etcd.Type != kubekeyapiv1alpha2.KubeKey},
		&etcd.CertsModule{},
		&etcd.InstallETCDBinaryModule{Skip: runtime.Cluster.Etcd.Type != kubekeyapiv1alpha2.KubeKey},
		&etcd.ConfigureModule{Skip: runtime.Cluster.Etcd.Type != kubekeyapiv1alpha2.KubeKey},
		&etcd.BackupModule{Skip: runtime.Cluster.Etcd.Type != kubekeyapiv1alpha2.KubeKey},
	}

	if !runtime.Arg.OnlyEtcd {
		m = append(m, []module.Module{
			&kubernetes.InstallKubeBinariesModule{},
			// init kubeVip on first master
			&loadbalancer.KubevipModule{Skip: !runtime.Cluster.ControlPlaneEndpoint.IsInternalLBEnabledVip()},
			&kubernetes.InitKubernetesModule{},
			&dns.ClusterDNSModule{},
			&kubernetes.StatusModule{},
			&kubernetes.JoinNodesModule{},
			// deploy kubeVip on other masters
			&loadbalancer.KubevipModule{Skip: !runtime.Cluster.ControlPlaneEndpoint.IsInternalLBEnabledVip()},
			&loadbalancer.HaproxyModule{Skip: !runtime.Cluster.ControlPlaneEndpoint.IsInternalLBEnabled()},
			&network.DeployNetworkPluginModule{},
			&kubernetes.ConfigureKubernetesModule{},
			&filesystem.ChownModule{},
			&certs.AutoRenewCertsModule{Skip: !runtime.Cluster.Kubernetes.EnableAutoRenewCerts()},
			&kubernetes.SecurityEnhancementModule{Skip: !runtime.Arg.SecurityEnhancement},
			&kubernetes.SaveKubeConfigModule{},
			&nodefeaturediscovery.NodeFeatureDiscoveryModule{},
			&anikata.Module{},
			&customscripts.CustomScriptsModule{Phase: "PostClusterInstall", Scripts: runtime.Cluster.System.PostClusterInstall},
			&storage.DeployLocalVolumeModule{Skip: !explicitLocal},
			&storage.CephInstallModule{Skip: !useCeph},
			&storage.SnapshotModule{},
			&anicertmanager.Module{},
			&anipostgresql.Module{},
			&anivalkey.Module{},
			&aninats.Module{},
			&anirustfs.Module{},
			&animilvus.Module{},
			&animetricsserver.Module{},
			&aniharbor.Module{},
			&anikubevirt.Module{},
			&anicdi.Module{},
			&anivolcano.Module{},
			&anigpu.Module{},
			&animetrics.Module{},
			&aniopensearch.Module{},
			&anifluentbit.Module{},
			&aniobservability.Module{},
			&aninotebook.Module{},
			&anitrainer.Module{},
			&anikfp.Module{},
			&anikserve.CRDsModule{},
			&anillmisvc.CRDsModule{},
			&anilws.Module{},
			&anihigress.Module{},
			&anikserve.Module{},
			&anillmisvc.Module{},
			&anicertmanager.PublicationModule{},
			&aniaccelerator.SecretsModule{},
			&aniinference.SecretsModule{},
			&aniresource.Module{},
			&anisessiongateway.Module{},
			&aniaccelerator.Module{},
			&animodel.Module{},
			&animodeldev.Module{},
			&aniinference.Module{},
			&anikb.Module{},
			&aniconsole.Module{},
			&aniboss.Module{},
			&anigovernance.Module{},
			&customscripts.CustomScriptsModule{Phase: "PostInstall", Scripts: runtime.Cluster.System.PostInstall},
		}...)
	}

	p := pipeline.Pipeline{
		Name:    "CreateClusterPipeline",
		Modules: m,
		Runtime: runtime,
	}
	if err := p.Start(); err != nil {
		return err
	}

	fmt.Print(`Installation is complete.

Please check the result using the command:

	kubectl get pod -A

`)

	return nil
}

// CreateCluster is the main function to create a cluster
func CreateCluster(args common.Argument, downloadCmd string) error {
	args.DownloadCommand = func(path, url string) string {
		// this is an extension point for downloading tools, for example users can set the timeout, proxy or retry under
		// some poor network environment. Or users even can choose another cli, it might be wget.
		// perhaps we should have a build-in download function instead of totally rely on the external one
		return fmt.Sprintf(downloadCmd, path, url)
	}

	var loaderType string
	if args.FilePath != "" {
		loaderType = common.File
	} else {
		loaderType = common.AllInOne
	}

	runtime, err := common.NewKubeRuntime(loaderType, args)
	if err != nil {
		return err
	}

	switch runtime.Cluster.Kubernetes.Type {
	case common.K3s:
		if err := NewK3sCreateClusterPipeline(runtime); err != nil {
			return err
		}
	case common.K8e:
		if err := NewK8eCreateClusterPipeline(runtime); err != nil {
			return err
		}
	case common.Kubernetes:
		fallthrough
	default:
		if err := NewCreateClusterPipeline(runtime); err != nil {
			return err
		}
	}
	return nil
}
