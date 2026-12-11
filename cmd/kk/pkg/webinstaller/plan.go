package webinstaller

import (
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
	artifact "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/artifact"
	binaries "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/binaries"
	confirm "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/bootstrap/confirm"
	customscripts "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/bootstrap/customscripts"
	os "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/bootstrap/os"
	precheck "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/bootstrap/precheck"
	registry "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/bootstrap/registry"
	certs "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/certs"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	container "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/container"
	module "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/module"
	etcd "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/etcd"
	filesystem "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/filesystem"
	images "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/images"
	kubernetes "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/kubernetes"
	loadbalancer "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/loadbalancer"
	dns "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/plugins/dns"
	network "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/plugins/network"
	nodefeaturediscovery "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/plugins/nodefeaturediscovery"
	storage "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/plugins/storage"
)

// Module factories mirror the four native pipelines, including their skip conditions.
func createModules(runtime *common.KubeRuntime) []module.Module {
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

	return m
}
func dependenciesModules(runtime *common.KubeRuntime) []module.Module {
	noArtifact := runtime.Arg.Artifact == ""

	m := []module.Module{
		&precheck.GreetingsModule{},
		&artifact.UnArchiveModule{Skip: noArtifact},
		&os.RepositoryModule{Skip: noArtifact},
		&os.RepositoryOnlineModule{Skip: !noArtifact},
		&filesystem.ChownWorkDirModule{},
		&customscripts.CustomScriptsModule{Phase: "PreInstall", Scripts: runtime.Cluster.System.PreInstall},
	}

	return m
}
func registryModules(runtime *common.KubeRuntime) []module.Module {
	noArtifact := runtime.Arg.Artifact == ""

	m := []module.Module{
		&precheck.GreetingsModule{},
		&artifact.UnArchiveModule{Skip: noArtifact},
		&binaries.RegistryPackageModule{},
		&os.ConfigureOSModule{Skip: runtime.Cluster.System.SkipConfigureOS},
		&registry.RegistryCertsModule{},
		&registry.InstallRegistryModule{},
		&filesystem.ChownWorkDirModule{},
	}

	return m
}
func pushModules(runtime *common.KubeRuntime) []module.Module {
	noArtifact := runtime.Arg.Artifact == ""

	m := []module.Module{
		&artifact.UnArchiveModule{Skip: noArtifact},
		&images.CopyImagesToRegistryModule{ImagePath: runtime.Arg.ImagesDir,
			ImageTransport: runtime.Arg.ImageTransport},
		&filesystem.ChownWorkDirModule{},
	}

	return m
}
