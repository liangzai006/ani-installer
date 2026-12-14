/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package kfp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	animodeldev "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/modeldev"
	aniresource "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/resource"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

type InstallKFPArgo struct{ common.KubeAction }

func (a *InstallKFPArgo) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/ani-kfp-argo")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	executor, err := animodeldev.ResolveArgoExecutor(rt, a.KubeConf)
	if err != nil {
		return err
	}
	options += anishared.HelmStringOption("executorImage", executor)

	runner := anishared.NewLocalRunner(rt)
	if _, err = runner.Cmd("kubectl apply --server-side --force-conflicts -f "+anishared.ShellQuote(chart+"/crds"), true); err != nil {
		return fmt.Errorf("apply KFP argo CRDs: %w", err)
	}
	command := "helm upgrade --install ani-kfp-argo " + chart + " --namespace kubeflow --create-namespace" + options + " --wait --wait-for-jobs --timeout 15m"
	if _, err = runner.Cmd(command, true); err != nil {
		return fmt.Errorf("install KFP argo: %w", err)
	}

	return nil
}

type InstallKFPMySQL struct{ common.KubeAction }

func (a *InstallKFPMySQL) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/ani-kfp-mysql")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}

	runner := anishared.NewLocalRunner(rt)
	command := "helm upgrade --install ani-kfp-mysql " + chart + " --namespace kubeflow --create-namespace" + options + " --wait --wait-for-jobs --timeout 15m"
	if _, err = runner.Cmd(command, true); err != nil {
		return fmt.Errorf("install KFP mysql: %w", err)
	}

	return nil
}

type InstallKFPBackend struct{ common.KubeAction }

func (a *InstallKFPBackend) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/ani-kfp")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}

	driver, launcher, _, err := anishared.ReadKFPImages(rt)
	if err != nil {
		return err
	}
	indexBytes, err := os.ReadFile(filepath.Join(rt.GetWorkDir(), "images", "index.json"))
	if err != nil {
		return err
	}
	var index ocispec.Index
	if err := json.Unmarshal(indexBytes, &index); err != nil {
		return err
	}
	entries := make(map[string]string, len(index.Manifests))
	for _, item := range index.Manifests {
		entries[item.Annotations[ocispec.AnnotationRefName]] = item.Digest.String()
	}
	authority, project, err := aniresource.ReadResourceImageProject(rt, a.KubeConf.Cluster.ANI.Public.HarborURL)
	if err != nil {
		return err
	}
	for _, item := range []struct{ key, source string }{{"driver", driver}, {"launcher", launcher}} {
		actual := entries[item.source+"-amd64"]
		if actual == "" {
			return fmt.Errorf("KFP %s image %s is missing from offline materials", item.key, item.source)
		}
		image, err := anishared.ManagedPlatformImage(authority, project, item.source)
		if err != nil {
			return err
		}
		base := image.Tag[:strings.LastIndex(image.Tag, ":")]
		options += anishared.HelmStringOption("images."+item.key, base+"@"+actual)
	}

	runner := anishared.NewLocalRunner(rt)
	if _, err = runner.Cmd("kubectl apply --server-side --force-conflicts -f "+anishared.ShellQuote(chart+"/crds"), true); err != nil {
		return fmt.Errorf("apply KFP CRDs: %w", err)
	}
	command := "helm upgrade --install ani-kfp " + chart + " --namespace kubeflow --create-namespace" + options + " --wait --wait-for-jobs --timeout 15m"
	if _, err = runner.Cmd(command, true); err != nil {
		return fmt.Errorf("install KFP backend: %w", err)
	}

	return nil
}

type InstallKFPEntry struct{ common.KubeAction }

func (a *InstallKFPEntry) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/ani-kfp-entry")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}

	runner := anishared.NewLocalRunner(rt)
	command := "helm upgrade --install ani-kfp-entry " + chart + " --namespace kubeflow --create-namespace" + options + " --wait --wait-for-jobs --timeout 15m"
	if _, err = runner.Cmd(command, true); err != nil {
		return fmt.Errorf("install KFP entry: %w", err)
	}

	if _, err = runner.Cmd("kubectl -n kubeflow wait certificate/ani-kfp-entry --for=condition=Ready --timeout=300s", true); err != nil {
		return err
	}

	return nil
}
