/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/

package network

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/aniassets"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/images"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/localexec"
	yamlutil "k8s.io/apimachinery/pkg/util/yaml"
)

// The Gateway API 1.6 experimental bundle is shared by KCN and inference.
// Envoy CRDs are applied separately before installing the controller Chart.
//
//go:embed gateway/*.yaml
var kcnGatewayFiles embed.FS

var kcnGatewayManifests = []string{"gateway-api.yaml", "envoy-crds.yaml"}

func gatewayPath(runtime connector.Runtime, file string) string {
	return filepath.Join(runtime.GetWorkDir(), "kcn-"+file)
}

type gatewayObject struct {
	Kind     string `json:"kind"`
	Metadata struct {
		Name string `json:"name"`
	} `json:"metadata"`
}

// Read CRD names from the shared Gateway API manifest for the install order.
func gatewayClusterResources(file string) ([]gatewayObject, error) {
	raw, err := kcnGatewayFiles.ReadFile("gateway/" + file)
	if err != nil {
		return nil, err
	}
	text := string(raw)
	dec := yamlutil.NewYAMLOrJSONDecoder(strings.NewReader(text), 4096)
	var result []gatewayObject
	for {
		var rawObject json.RawMessage
		if err := dec.Decode(&rawObject); err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}
		if len(rawObject) == 0 || string(rawObject) == "null" {
			continue
		}
		var obj gatewayObject
		if err := json.Unmarshal(rawObject, &obj); err != nil {
			return nil, err
		}
		switch obj.Kind {
		case "CustomResourceDefinition", "Namespace", "ClusterRole", "ClusterRoleBinding", "ValidatingAdmissionPolicy", "ValidatingAdmissionPolicyBinding", "MutatingWebhookConfiguration":
			if obj.Metadata.Name == "" {
				return nil, fmt.Errorf("Gateway manifest %s has an unnamed %s", file, obj.Kind)
			}
			result = append(result, obj)
		}
	}
	return result, nil
}

type deployKCNGatewayAction struct{ common.KubeAction }

func (a *deployKCNGatewayAction) Execute(runtime connector.Runtime) error {
	runner := localexec.New(runtime)
	for _, file := range kcnGatewayManifests {
		raw, err := kcnGatewayFiles.ReadFile("gateway/" + file)
		if err != nil {
			return err
		}
		if err := os.WriteFile(gatewayPath(runtime, file), raw, 0600); err != nil {
			return err
		}
	}
	kubectl := "kubectl --request-timeout=60s "
	run := func(cmd string) error {
		if _, err := runner.Cmd(kubectl+cmd, true); err != nil {
			return fmt.Errorf("KCN Gateway %s: %w", cmd, err)
		}
		return nil
	}
	if err := run("apply --server-side --force-conflicts -f " + gatewayPath(runtime, "gateway-api.yaml")); err != nil {
		return err
	}
	shared, err := gatewayClusterResources("gateway-api.yaml")
	if err != nil {
		return err
	}
	for _, obj := range shared {
		if obj.Kind == "CustomResourceDefinition" {
			if err := run("wait --for=condition=Established crd/" + obj.Metadata.Name + " --timeout=180s"); err != nil {
				return err
			}
		}
	}
	if err := run("apply --server-side --force-conflicts -f " + gatewayPath(runtime, "envoy-crds.yaml")); err != nil {
		return err
	}
	for _, name := range []string{"backends.gateway.envoyproxy.io", "envoyproxies.gateway.envoyproxy.io"} {
		if err := run("wait --for=condition=Established crd/" + name + " --timeout=180s"); err != nil {
			return err
		}
	}
	chart := aniassets.Path(runtime, "ani/charts/gateway-helm")
	gateway := images.GetImage(runtime, a.KubeConf, "kcn-gateway").ImageName()
	envoy := images.GetImage(runtime, a.KubeConf, "kcn-envoy").ImageName()
	ratelimit := images.GetImage(runtime, a.KubeConf, "kcn-ratelimit").ImageName()
	shutdown := images.GetImage(runtime, a.KubeConf, "kcn-shutdown").ImageName()
	cmd := fmt.Sprintf("helm upgrade --install eg %s --namespace envoy-gateway-system --create-namespace --set-string global.images.envoyGateway.image=%s --set-string global.images.ratelimit.image=%s --set-string kcn.envoyImage=%s --set-string kcn.shutdownImage=%s --set-string config.envoyGateway.provider.kubernetes.shutdownManager.image=%s --wait --timeout 15m", chart, gateway, ratelimit, envoy, shutdown, shutdown)
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install Envoy Gateway: %w", err)
	}
	return nil
}
