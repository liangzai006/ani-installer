/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package shared

import (
	"fmt"
	"os"
	"path"
	"strings"

	reference "github.com/docker/distribution/reference"
	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"sigs.k8s.io/yaml"
)

func rewriteDestination(name string, rewrite *api.NamespaceRewrite) string {
	if rewrite == nil || rewrite.Policy != api.ChangePrefix {
		return name
	}
	i := strings.LastIndex(name, "/")
	if i < 0 {
		return name
	}
	namespace, leaf := name[:i], name[i:]
	match := ""
	for _, src := range rewrite.Src {
		if strings.Contains(namespace, src) {
			match = src
		}
	}
	if match == "" {
		namespace = rewrite.Dest + "/" + namespace
	} else {
		namespace = strings.ReplaceAll(namespace, match, rewrite.Dest)
	}
	return namespace + leaf
}

func RepositoryForRegistry(host, original string, rewrite *api.NamespaceRewrite) (string, error) {
	name, err := reference.ParseNormalizedNamed(original)
	if err != nil || original == "" {
		return "", fmt.Errorf("invalid image repository")
	}
	if _, tagged := name.(reference.NamedTagged); tagged {
		return "", fmt.Errorf("image repository must not contain a tag")
	}
	if _, canonical := name.(reference.Canonical); canonical {
		return "", fmt.Errorf("image repository must not contain a digest")
	}
	destination := rewriteDestination(reference.Path(name)+":latest", rewrite)
	result := host + "/" + strings.TrimSuffix(destination, ":latest")
	parsed, err := reference.ParseNormalizedNamed(result)
	if err != nil || reference.Domain(parsed) != host {
		return "", fmt.Errorf("invalid rewritten image repository")
	}
	return result, nil
}

func RegistryImage(host, original string, rewrite *api.NamespaceRewrite) (string, error) {
	name, err := reference.ParseNormalizedNamed(original)
	if err != nil {
		return "", fmt.Errorf("invalid NATS image reference")
	}
	tag, ok := name.(reference.NamedTagged)
	if !ok {
		return "", fmt.Errorf("NATS image requires an explicit tag")
	}
	if _, canonical := name.(reference.Canonical); canonical {
		return "", fmt.Errorf("NATS image digest is unsupported")
	}
	repository, err := RepositoryForRegistry(host, reference.TrimNamed(name).String(), rewrite)
	if err != nil {
		return "", err
	}
	return repository + ":" + tag.Tag(), nil
}

func ValidateRegistry(host string) error {
	if host == "" || strings.ContainsAny(host, "/@ \t\r\n") {
		return fmt.Errorf("ANI certificate installation requires a private registry host")
	}
	name, err := reference.ParseNormalizedNamed(host + "/ani/check:latest")
	if err != nil || reference.Domain(name) != host {
		return fmt.Errorf("invalid ANI private registry host %q", host)
	}
	return nil
}

type ModelDevImage struct{ Source, Target, Tag string }

func ManagedPlatformImage(authority, project, source string) (ModelDevImage, error) {
	name, err := reference.ParseNormalizedNamed(source)
	if err != nil {
		return ModelDevImage{}, err
	}
	tagged, ok := name.(reference.NamedTagged)
	if !ok {
		return ModelDevImage{}, fmt.Errorf("image requires a tag")
	}
	base := authority + "/" + project + "/" + path.Base(reference.Path(name))
	target := base + ":" + tagged.Tag()
	if strings.HasPrefix(tagged.Tag(), "sha256-") {
		target = base + "@sha256:" + strings.TrimPrefix(tagged.Tag(), "sha256-")
	}
	return ModelDevImage{Source: source, Target: target, Tag: base + ":" + tagged.Tag()}, nil
}

func ReadKFPImages(rt connector.Runtime) (driver, launcher, executor string, err error) {
	raw, err := os.ReadFile(MaterialPath(rt, "ani/charts/ani-kfp/values.yaml"))
	if err != nil {
		return "", "", "", err
	}
	var config struct {
		Images struct {
			Driver   string `json:"driver"`
			Launcher string `json:"launcher"`
			Argoexec string `json:"argoexec"`
		} `json:"images"`
	}
	if err := yaml.Unmarshal(raw, &config); err != nil {
		return "", "", "", err
	}
	if config.Images.Driver == "" || config.Images.Launcher == "" || config.Images.Argoexec == "" {
		return "", "", "", fmt.Errorf("KFP runtime images are missing from chart values")
	}
	return config.Images.Driver, config.Images.Launcher, config.Images.Argoexec, nil
}
