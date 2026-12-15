/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package milvus

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/files"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/yaml"
)

type MilvusValues struct {
	ExternalS3 struct {
		Enabled bool   `json:"enabled"`
		Host    string `json:"host"`
		Port    int    `json:"port"`
		UseSSL  bool   `json:"useSSL"`
		Bucket  string `json:"bucketName"`
		Prefix  string `json:"rootPath"`
	} `json:"externalS3"`
	Standalone struct {
		Persistence struct {
			PVC struct {
				StorageClass string `json:"storageClass"`
			} `json:"persistentVolumeClaim"`
		} `json:"persistence"`
		ExtraEnv []struct {
			Name      string `json:"name"`
			ValueFrom struct {
				SecretKeyRef struct {
					Name string `json:"name"`
					Key  string `json:"key"`
				} `json:"secretKeyRef"`
			} `json:"valueFrom"`
		} `json:"extraEnv"`
	} `json:"standalone"`
	Etcd struct {
		Persistence struct {
			StorageClass string `json:"storageClass"`
		} `json:"persistence"`
	} `json:"etcd"`
}

func ReadMilvusValues(rts ...connector.Runtime) ([]byte, MilvusValues, error) {
	var values MilvusValues
	raw, err := os.ReadFile(anishared.OptionalMaterialPath("ani/charts/milvus/values.yaml", rts...))
	if err != nil {
		return nil, values, err
	}
	if err := yaml.Unmarshal(raw, &values); err != nil {
		return nil, values, err
	}
	if !values.ExternalS3.Enabled || !values.ExternalS3.UseSSL || !((values.ExternalS3.Host == "ani-rustfs-svc.ani-platform.svc.cluster.local" && values.ExternalS3.Port == 9000) || (values.ExternalS3.Host == RgwServiceHost && values.ExternalS3.Port == 443)) {
		return nil, values, fmt.Errorf("Milvus requires the configured RustFS or Ceph RGW HTTPS service")
	}
	for _, storage := range []string{values.Standalone.Persistence.PVC.StorageClass, values.Etcd.Persistence.StorageClass} {
		if storage != "" && len(validation.IsDNS1123Subdomain(storage)) != 0 {
			return nil, values, fmt.Errorf("Milvus requires valid storage classes")
		}
	}
	return raw, values, nil
}

type PrepareMilvusStorage struct{ common.KubeAction }

func (a *PrepareMilvusStorage) Execute(rt connector.Runtime) error {
	_, values, err := ReadMilvusValues(rt)
	if err != nil {
		return err
	}
	if values.ExternalS3.Host == RgwServiceHost {
		return PrepareMilvusRGW(rt, a.KubeConf, values)
	}
	storageChart := anishared.MaterialPath(rt, "ani/charts/ani-s3-bootstrap")
	storageOptions, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	storageOptions += anishared.HelmStringOption("profile", "milvus")
	storageOptions += anishared.HelmStringOption("milvus.owner", rt.GetObjName())
	storageOptions += anishared.HelmStringOption("milvus.bucket", values.ExternalS3.Bucket)
	storageOptions += anishared.HelmStringOption("milvus.rootPath", values.ExternalS3.Prefix)
	_, err = anishared.NewLocalRunner(rt).Cmd("helm upgrade --install ani-milvus-storage "+storageChart+" --namespace ani-platform --create-namespace"+storageOptions+" --wait --wait-for-jobs --timeout 15m", true)
	return err
}

type InstallMilvus struct{ common.KubeAction }

func (a *InstallMilvus) Execute(rt connector.Runtime) (result error) {
	host := a.KubeConf.Cluster.Registry.PrivateRegistry
	if err := anishared.ValidateRegistry(host); err != nil {
		return err
	}
	chart := anishared.MaterialPath(rt, "ani/charts/milvus")
	registry := map[string]interface{}{"imageRegistry": host}
	if rewrite := a.KubeConf.Cluster.Registry.NamespaceRewrite; rewrite != nil {
		registry["namespaceRewrite"] = rewrite
	}
	options, err := anishared.HelmOverrideArgs(map[string]interface{}{"global": registry})
	if err != nil {
		return err
	}
	helm := files.NewKubeBinary("helm", runtime.GOARCH, api.DefaultHelmVersion, rt.GetWorkDir(), nil).Path()
	kubeconfig := filepath.Join(rt.GetWorkDir(), "config-"+a.KubeConf.ClusterName)
	// Defer the optional test workload until the installation flow is complete.
	args := []string{"upgrade", "--install", "ani-milvus", chart, "--kubeconfig", kubeconfig, "--namespace", "ani-platform"}
	args = append(args, options...)
	args = append(args, "--set", "ani.verify.enabled=false", "--wait", "--wait-for-jobs", "--timeout", "20m")
	cmd := exec.Command(helm, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if output := rt.(*common.KubeRuntime).InstallOutput; output != nil {
		cmd.Stdout, cmd.Stderr = output, output
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("install Milvus: %w", err)
	}
	return nil
}
