/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/

package storage

import (
	"embed"
	"strings"
	"text/template"

	sprig "github.com/Masterminds/sprig/v3"
	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/images"
)

//go:embed ceph/*.yaml
var cephFiles embed.FS

var cephImageSources = []string{
	"docker.io/rook/ceph:v1.20.7",
	"quay.io/ceph/ceph:v20.2.4",
	"quay.io/cephcsi/ceph-csi-operator:v1.0.4",
	"quay.io/cephcsi/cephcsi:v3.17.1",
	"quay.io/csiaddons/k8s-sidecar:v0.14.0",
	"registry.k8s.io/sig-storage/csi-attacher:v4.12.0",
	"registry.k8s.io/sig-storage/csi-node-driver-registrar:v2.17.0",
	"registry.k8s.io/sig-storage/csi-provisioner:v6.2.0",
	"registry.k8s.io/sig-storage/csi-resizer:v2.1.0",
	"registry.k8s.io/sig-storage/csi-snapshotter:v8.5.0",
}

func cephTemplate(file string) *template.Template {
	raw, err := cephFiles.ReadFile("ceph/" + file)
	if err != nil {
		panic(err)
	}
	return template.Must(template.New(file).Funcs(sprig.TxtFuncMap()).Parse(string(raw)))
}

func cephTemplateValues(cfg api.CephCfg, registry api.RegistryConfig) map[string]interface{} {
	imageValues := map[string]string{}
	for _, source := range cephImageSources {
		imageValues[source] = source
		if registry.PrivateRegistry != "" {
			parts := strings.Split(source, "/")
			nameTag := strings.SplitN(parts[len(parts)-1], ":", 2)
			image := images.Image{RepoAddr: registry.PrivateRegistry, Namespace: strings.Join(parts[1:len(parts)-1], "/"), Repo: nameTag[0], Tag: nameTag[1], NamespaceRewrite: registry.NamespaceRewrite}
			imageValues[source] = image.ImageName()
		}
	}
	nodes := make([]map[string]interface{}, 0, len(cfg.Nodes))
	for _, node := range cfg.Nodes {
		nodes = append(nodes, map[string]interface{}{"name": node.Name, "devices": node.Devices})
	}
	storage := map[string]interface{}{"nodes": nodes}
	if cfg.ReplicaSize > 0 {
		storage["replicaSize"] = cfg.ReplicaSize
	}
	return map[string]interface{}{"Values": map[string]interface{}{"storage": storage, "images": imageValues}}
}
