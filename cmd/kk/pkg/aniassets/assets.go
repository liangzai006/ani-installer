/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package aniassets

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

// Path lets an operator provide site-specific local values and falls back to
// the same ordinary files extracted by the native artifact phase.
func Path(rt connector.Runtime, path string) string {
	if _, err := os.Stat(path); err == nil || rt == nil {
		return path
	}
	return filepath.Join(rt.GetWorkDir(), path)
}

// CopyToArtifact stages ANI's existing chart, values and YAML files inside the
// 3.1 artifact tree; it does not introduce another manifest resource format.
var materialPaths = []string{
	"modeldev", "materials/trivy", "charts/ani-kb", "charts/ani-modeldev-webhook", "charts/ani-s3-bootstrap", "charts/ani-fluent-bit", "charts/ani-ceph-rgw",
	"scripts/enable-image-space.sh", "scripts/allow-modelscope-egress.sh", "scripts/vm-iso",
	"charts/gateway-helm", "charts/kata-deploy", "charts/volcano-vgpu-device-plugin",
	"charts/hcu-label-node", "charts/k8s-hcu-plugin",
	"charts/dl-nma", "charts/dl-device-plugin",
	"charts/ani-kfp", "charts/ani-kfp-argo", "charts/ani-kfp-mysql", "charts/ani-kfp-entry", "charts/ani-modeldev", "charts/ani-accelerator", "charts/ani-boss-console", "charts/ani-console", "charts/ani-governance", "charts/ani-inference", "charts/ani-model", "charts/ani-observability", "charts/ani-postgresql", "charts/ani-resource", "charts/ani-session-gateway", "charts/ani-valkey",
	"charts/cdi", "charts/cdi-operator", "charts/cert-manager", "charts/harbor", "charts/higress", "charts/kserve", "charts/kserve-crd", "charts/kube-prometheus-stack", "charts/kubeflow-trainer", "charts/kubevirt", "charts/kubevirt-operator", "charts/llmisvc-crd", "charts/llmisvc-resources", "charts/lws", "charts/metrics-server", "charts/milvus", "charts/nats", "charts/opensearch", "charts/rustfs", "charts/volcano",
	"charts/cloudnative-pg", "charts/notebook-controller",
}

const ModelDevCompilerImage = "docker.changqingyun.cn/ani/modeldev-compiler:v1.8.0-rc.2"

// MaterialPaths returns the ANI paths staged by the native artifact exporter.
func MaterialPaths() []string {
	return slices.Clone(materialPaths)
}

func CopyToArtifact(source, destination string) error {
	for _, name := range materialPaths {
		root := filepath.Join(source, name)
		if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(source, path)
			if err != nil {
				return err
			}
			if strings.HasPrefix(rel, "..") {
				return fmt.Errorf("invalid ANI material path")
			}
			target := filepath.Join(destination, rel)
			if entry.IsDir() {
				if rel == filepath.Join("modeldev", "compiler") {
					return filepath.SkipDir
				}
				return os.MkdirAll(target, 0700)
			}
			if !entry.Type().IsRegular() {
				return fmt.Errorf("ANI material %s must be a regular file", path)
			}
			if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				return err
			}
			input, err := os.Open(path)
			if err != nil {
				return err
			}
			defer input.Close()
			if current, statErr := os.Lstat(target); statErr == nil && !current.Mode().IsRegular() {
				return fmt.Errorf("ANI artifact target %s must be a regular file", target)
			} else if statErr != nil && !os.IsNotExist(statErr) {
				return statErr
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(out, input)
			closeErr := out.Close()
			if copyErr != nil {
				return copyErr
			}
			return closeErr
		}); err != nil {
			return err
		}
	}
	return nil
}

// Validate checks that each material used by the ANI installation exists.
func Validate(rt connector.Runtime) error {
	for _, name := range materialPaths {
		path := Path(rt, filepath.Join("ani", name))
		info, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("ANI material %s unavailable: %w", name, err)
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("ANI material %s must be a file or directory", name)
		}
	}
	return nil
}
