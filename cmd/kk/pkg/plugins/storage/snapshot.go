/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/

package storage

import (
	"embed"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"text/template"

	sprig "github.com/Masterminds/sprig/v3"
	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/images"
	"k8s.io/apimachinery/pkg/util/validation"
)

//go:embed snapshot/*.yaml
var snapshotFiles embed.FS

var snapshotManifests = []string{"crd-volumesnapshotclasses.yaml", "crd-volumesnapshotcontents.yaml", "crd-volumesnapshots.yaml", "controller.yaml", "classes.yaml"}

func snapshotTemplate(file string) *template.Template {
	raw, err := snapshotFiles.ReadFile("snapshot/" + file)
	if err != nil {
		panic(err)
	}
	return template.Must(template.New(file).Funcs(sprig.TxtFuncMap()).Parse(string(raw)))
}

func snapshotImage(registry api.RegistryConfig) string {
	if registry.PrivateRegistry == "" {
		return "registry.k8s.io/sig-storage/snapshot-controller:v8.5.0"
	}
	image := images.Image{RepoAddr: registry.PrivateRegistry, Namespace: "sig-storage", Repo: "snapshot-controller", Tag: "v8.5.0", NamespaceRewrite: registry.NamespaceRewrite}
	return image.ImageName()
}

func snapshotManifestPath(file string) string {
	return filepath.Join(common.KubeConfigDir, "snapshot-"+file)
}

type snapshotResource struct {
	kind, name, namespace string
}

var snapshotCRDs = []string{"volumesnapshotclasses.snapshot.storage.k8s.io", "volumesnapshotcontents.snapshot.storage.k8s.io", "volumesnapshots.snapshot.storage.k8s.io"}

func getSnapshotOwned(runtime connector.Runtime, resource snapshotResource, owner string) (bool, error) {
	cmd := "/usr/local/bin/kubectl get " + resource.kind + "/" + resource.name + " --ignore-not-found -o json"
	if resource.namespace != "" {
		cmd += " -n " + resource.namespace
	}
	out, err := runtime.GetRunner().SudoCmd(cmd, false)
	if err != nil {
		return false, fmt.Errorf("check snapshot %s/%s: %w", resource.kind, resource.name, err)
	}
	if strings.TrimSpace(out) == "" {
		return false, nil
	}
	var obj struct {
		Metadata struct {
			Labels map[string]string `json:"labels"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal([]byte(out), &obj); err != nil {
		return false, err
	}
	if obj.Metadata.Labels["ani.io/managed-by"] != owner {
		return false, fmt.Errorf("existing %s/%s is not owned by this cluster", resource.kind, resource.name)
	}
	return true, nil
}

type checkSnapshotOwnership struct{ common.KubeAction }

func (a *checkSnapshotOwnership) Execute(runtime connector.Runtime) error {
	owner := a.KubeConf.ClusterName
	if owner == "" || len(validation.IsValidLabelValue(owner)) != 0 {
		return fmt.Errorf("snapshot controller requires a valid nonempty cluster name")
	}
	if a.KubeConf.Cluster.Registry.NamespaceOverride != "" {
		return fmt.Errorf("snapshot controller does not yet support registry.namespaceOverride")
	}
	classCRDPresent := false
	for i, name := range snapshotCRDs {
		present, err := getSnapshotOwned(runtime, snapshotResource{kind: "crd", name: name}, owner)
		if err != nil {
			return err
		}
		if i == 0 {
			classCRDPresent = present
		}
	}
	resources := []snapshotResource{
		{kind: "clusterrole", name: "ani-snapshot-controller-runner"},
		{kind: "clusterrolebinding", name: "ani-snapshot-controller-role"},
		{kind: "serviceaccount", name: "ani-snapshot-controller", namespace: "kube-system"},
		{kind: "role", name: "ani-snapshot-controller-leaderelection", namespace: "kube-system"},
		{kind: "rolebinding", name: "ani-snapshot-controller-leaderelection", namespace: "kube-system"},
		{kind: "deployment", name: "ani-snapshot-controller", namespace: "kube-system"},
	}
	if a.KubeConf.Arg.StorageMode == "ceph" && classCRDPresent {
		resources = append(resources,
			snapshotResource{kind: "volumesnapshotclass", name: "ani-rbd-retain"},
			snapshotResource{kind: "volumesnapshotclass", name: "ani-rbd-delete"},
			snapshotResource{kind: "volumesnapshotclass", name: "ani-cephfs-retain"},
		)
	}
	for _, resource := range resources {
		if _, err := getSnapshotOwned(runtime, resource, owner); err != nil {
			return err
		}
	}
	if err := checkOtherSnapshotControllers(runtime, owner); err != nil {
		return err
	}
	if a.KubeConf.Arg.StorageMode == "ceph" {
		return checkCephSnapshotDependencies(runtime)
	}
	return nil
}

func checkOtherSnapshotControllers(runtime connector.Runtime, owner string) error {
	out, err := runtime.GetRunner().SudoCmd("/usr/local/bin/kubectl get deployments -A -o json", false)
	if err != nil {
		return err
	}
	var list struct {
		Items []struct {
			Metadata struct {
				Name, Namespace string
				Labels          map[string]string `json:"labels"`
			} `json:"metadata"`
			Spec struct {
				Template struct {
					Spec struct {
						Containers []struct{ Name, Image string } `json:"containers"`
					} `json:"spec"`
				} `json:"template"`
			} `json:"spec"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return fmt.Errorf("parse deployments for snapshot controller: %w", err)
	}
	for _, item := range list.Items {
		for _, container := range item.Spec.Template.Spec.Containers {
			base := container.Image[strings.LastIndex(container.Image, "/")+1:]
			imageName := strings.SplitN(strings.SplitN(base, ":", 2)[0], "@", 2)[0]
			if container.Name != "snapshot-controller" && imageName != "snapshot-controller" {
				continue
			}
			if item.Metadata.Name != "ani-snapshot-controller" || item.Metadata.Namespace != "kube-system" || item.Metadata.Labels["ani.io/managed-by"] != owner {
				return fmt.Errorf("another snapshot controller deployment exists: %s/%s", item.Metadata.Namespace, item.Metadata.Name)
			}
		}
	}
	return nil
}

func checkCephSnapshotDependencies(runtime connector.Runtime) error {
	for _, item := range []struct{ class, driver, secret string }{
		{"ani-block", "rook-ceph.rbd.csi.ceph.com", "rook-csi-rbd-provisioner"},
		{"ani-cephfs", "rook-ceph.cephfs.csi.ceph.com", "rook-csi-cephfs-provisioner"},
	} {
		out, err := runtime.GetRunner().SudoCmd("/usr/local/bin/kubectl get storageclass/"+item.class+" -o json", false)
		if err != nil {
			return fmt.Errorf("Ceph snapshot storage class %s: %w", item.class, err)
		}
		if err := validateCephSnapshotClass([]byte(out), item.driver, item.secret); err != nil {
			return fmt.Errorf("storage class %s: %w", item.class, err)
		}
		for _, cmd := range []string{"/usr/local/bin/kubectl get csidriver/" + item.driver + " -o name", "/usr/local/bin/kubectl -n rook-ceph get secret/" + item.secret + " -o name"} {
			if _, err := runtime.GetRunner().SudoCmd(cmd, false); err != nil {
				return fmt.Errorf("Ceph snapshot dependency: %w", err)
			}
		}
	}
	return nil
}

func validateCephSnapshotClass(raw []byte, driver, secret string) error {
	var class struct {
		Provisioner string            `json:"provisioner"`
		Parameters  map[string]string `json:"parameters"`
	}
	if err := json.Unmarshal(raw, &class); err != nil {
		return err
	}
	if class.Provisioner != driver || class.Parameters["clusterID"] != "rook-ceph" || class.Parameters["csi.storage.k8s.io/provisioner-secret-name"] != secret || class.Parameters["csi.storage.k8s.io/provisioner-secret-namespace"] != "rook-ceph" {
		return fmt.Errorf("does not match the Ceph snapshot configuration")
	}
	return nil
}

type deploySnapshotController struct{ common.KubeAction }

func (a *deploySnapshotController) Execute(runtime connector.Runtime) error {
	for _, file := range snapshotManifests[:3] {
		if _, err := runtime.GetRunner().SudoCmd("/usr/local/bin/kubectl apply --server-side -f "+snapshotManifestPath(file), true); err != nil {
			return fmt.Errorf("install snapshot CRD %s: %w", file, err)
		}
	}
	cmds := []string{
		"/usr/local/bin/kubectl wait --for=condition=Established --timeout=180s crd/" + strings.Join(snapshotCRDs, " crd/"),
		"/usr/local/bin/kubectl apply --server-side -f " + snapshotManifestPath("controller.yaml"),
		"/usr/local/bin/kubectl -n kube-system rollout status deployment/ani-snapshot-controller --timeout=600s",
	}
	if a.KubeConf.Arg.StorageMode == "ceph" {
		cmds = append(cmds, "/usr/local/bin/kubectl apply --server-side -f "+snapshotManifestPath("classes.yaml"))
	}
	for _, cmd := range cmds {
		if _, err := runtime.GetRunner().SudoCmd(cmd, true); err != nil {
			return fmt.Errorf("install snapshot controller: %w", err)
		}
	}
	return nil
}
