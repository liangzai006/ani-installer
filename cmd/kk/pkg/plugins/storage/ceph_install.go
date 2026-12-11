/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/

package storage

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

var cephManifests = []string{"crds.yaml", "common.yaml", "csi-operator.yaml", "operator.yaml", "cluster.yaml", "toolbox.yaml", "filesystem.yaml", "storageclass-rbd.yaml", "storageclass-cephfs.yaml"}

func cephManifestPath(file string) string {
	return filepath.Join(common.KubeConfigDir, "ceph-"+file)
}

func checkCephStorageClasses(runtime connector.Runtime) error {
	out, err := runtime.GetRunner().SudoCmd("/usr/local/bin/kubectl get storageclass -o json", false)
	if err != nil {
		return err
	}
	var result struct {
		Items []struct {
			Metadata struct {
				Name        string            `json:"name"`
				Annotations map[string]string `json:"annotations"`
			} `json:"metadata"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		return fmt.Errorf("parse storage classes: %w", err)
	}
	for _, item := range result.Items {
		if item.Metadata.Name != "ani-block" && (item.Metadata.Annotations["storageclass.kubernetes.io/is-default-class"] == "true" || item.Metadata.Annotations["storageclass.beta.kubernetes.io/is-default-class"] == "true") {
			return fmt.Errorf("existing default storage class %s prevents setting ani-block as default", item.Metadata.Name)
		}
	}
	return nil
}

type deployCeph struct{ common.KubeAction }

func (a *deployCeph) Execute(runtime connector.Runtime) error {
	cmds := []string{
		"/usr/local/bin/kubectl apply --server-side --force-conflicts -f " + cephManifestPath("crds.yaml"),
		"/usr/local/bin/kubectl apply --server-side --force-conflicts -f " + cephManifestPath("common.yaml"),
		"/usr/local/bin/kubectl apply --server-side --force-conflicts -f " + cephManifestPath("csi-operator.yaml"),
		"/usr/local/bin/kubectl wait --for=condition=Established --timeout=180s crd/cephclusters.ceph.rook.io crd/cephblockpools.ceph.rook.io crd/cephfilesystems.ceph.rook.io crd/cephfilesystemsubvolumegroups.ceph.rook.io crd/operatorconfigs.csi.ceph.io crd/drivers.csi.ceph.io",
		"/usr/local/bin/kubectl apply --server-side --force-conflicts -f " + cephManifestPath("operator.yaml"),
		"/usr/local/bin/kubectl -n rook-ceph rollout status deployment/rook-ceph-operator --timeout=600s",
		"/usr/local/bin/kubectl -n rook-ceph rollout status deployment/ceph-csi-controller-manager --timeout=600s",
		"/usr/local/bin/kubectl apply --server-side --force-conflicts -f " + cephManifestPath("cluster.yaml"),
		"/usr/local/bin/kubectl -n rook-ceph wait cephcluster/rook-ceph --for=jsonpath=.status.phase=Ready --timeout=1200s",
		"/usr/local/bin/kubectl apply --server-side --force-conflicts -f " + cephManifestPath("toolbox.yaml"),
		"/usr/local/bin/kubectl apply --server-side --force-conflicts -f " + cephManifestPath("filesystem.yaml"),
		"/usr/local/bin/kubectl -n rook-ceph wait cephfilesystem/ani-fs --for=jsonpath=.status.phase=Ready --timeout=600s",
		"/usr/local/bin/kubectl apply --server-side --force-conflicts -f " + cephManifestPath("storageclass-rbd.yaml"),
		"/usr/local/bin/kubectl -n rook-ceph wait cephblockpool/ani-block-pool --for=jsonpath=.status.phase=Ready --timeout=600s",
		"/usr/local/bin/kubectl apply --server-side --force-conflicts -f " + cephManifestPath("storageclass-cephfs.yaml"),
	}
	for _, cmd := range cmds {
		if _, err := runtime.GetRunner().SudoCmd(cmd, true); err != nil {
			return fmt.Errorf("Ceph installation failed: %w", err)
		}
	}
	return nil
}

type setCephDefaultStorageClass struct{ common.KubeAction }

func (a *setCephDefaultStorageClass) Execute(runtime connector.Runtime) error {
	if !a.KubeConf.Cluster.Storage.Ceph.MakeDefaultStorageClass {
		return nil
	}
	if err := checkCephStorageClasses(runtime); err != nil {
		return err
	}
	if _, err := runtime.GetRunner().SudoCmd("/usr/local/bin/kubectl annotate --overwrite storageclass ani-block storageclass.kubernetes.io/is-default-class=true", true); err != nil {
		return fmt.Errorf("set default Ceph storage class: %w", err)
	}
	return nil
}
