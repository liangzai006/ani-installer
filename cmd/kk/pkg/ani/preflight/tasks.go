/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package preflight

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	aniharbor "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/harbor"
	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	animilvus "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/milvus"
	animodeldev "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/modeldev"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/aniassets"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"sigs.k8s.io/yaml"
)

type CheckANIInputs struct{ common.KubeAction }

func (a *CheckANIInputs) Execute(rt connector.Runtime) error {
	gateway := a.KubeConf.Cluster.ANI.Inference.Gateway.PublicBaseURL
	if gateway != "" {
		u, err := url.Parse(gateway)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("ANI inference gateway publicBaseURL must be an HTTP or HTTPS URL")
		}
	}
	if a.KubeConf.Arg.OnlyEtcd || a.KubeConf.Arg.IgnoreErr {
		return fmt.Errorf("ANI requires a complete cluster installation without --ignore-err")
	}
	if a.KubeConf.Cluster.Kubernetes.Type != "" && a.KubeConf.Cluster.Kubernetes.Type != common.Kubernetes {
		return fmt.Errorf("ANI requires the native Kubernetes cluster flow")
	}
	if a.KubeConf.Cluster.Kubernetes.ContainerManager != common.Containerd {
		return fmt.Errorf("ANI requires containerd")
	}
	if !strings.EqualFold(a.KubeConf.Cluster.Network.Plugin, "kcn") {
		return fmt.Errorf("the ANI Resource flow requires KCN")
	}
	if err := anishared.ValidateRegistry(a.KubeConf.Cluster.Registry.PrivateRegistry); err != nil {
		return err
	}
	if err := aniassets.Validate(rt); err != nil {
		return err
	}
	indexBytes, err := os.ReadFile(filepath.Join(rt.GetWorkDir(), "images", "index.json"))
	if err != nil {
		return fmt.Errorf("read offline image index: %w", err)
	}
	if _, _, err = aniharbor.ScannerMaterials(anishared.MaterialPath(rt, "ani/materials/trivy")); err != nil {
		return fmt.Errorf("Trivy offline materials: %w", err)
	}
	var kubelet map[string]interface{}
	if err := yaml.Unmarshal(a.KubeConf.Cluster.Kubernetes.KubeletConfiguration.Raw, &kubelet); err != nil || kubelet["serverTLSBootstrap"] != true {
		return fmt.Errorf("ANI metrics-server requires kubeletConfiguration.serverTLSBootstrap: true")
	}
	_, milvus, err := animilvus.ReadMilvusValues(rt)
	if err != nil {
		return err
	}
	if milvus.ExternalS3.Host == animilvus.RgwServiceHost && (a.KubeConf.Arg.StorageMode != "ceph" || milvus.ExternalS3.Bucket != "ani-milvus-objects") {
		return fmt.Errorf("Milvus RGW requires Ceph storage and bucket ani-milvus-objects")
	}
	_, harbor, err := aniharbor.ReadConfiguredHarborValues(rt, a.KubeConf.Cluster.ANI.Public.HarborURL)
	if err != nil {
		return err
	}
	var resource struct {
		ImageRuntime struct {
			Enabled bool `json:"enabled"`
			Port    int  `json:"port"`
		} `json:"imageRuntime"`
		Runtime struct {
			Configuration struct {
				Image struct {
					HarborURL string `json:"harbor_url"`
				} `json:"image"`
			} `json:"configuration"`
		} `json:"runtime"`
	}
	raw, err := os.ReadFile(anishared.MaterialPath(rt, "ani/charts/ani-resource/values.yaml"))
	if err != nil {
		return err
	}
	if err = yaml.Unmarshal(raw, &resource); err != nil {
		return err
	}
	if a.KubeConf.Cluster.ANI.Public.HarborURL == "" && resource.Runtime.Configuration.Image.HarborURL != harbor.ExternalURL {
		return fmt.Errorf("Resource Harbor URL must match Harbor externalURL")
	}
	if strings.Contains(strings.ToLower(harbor.ExternalURL), ".invalid") {
		return fmt.Errorf("configure the Harbor externalURL and certificate for the target environment")
	}
	var session struct {
		PublicWebSocketURL string `json:"publicWebSocketURL"`
		ConsoleOrigin      string `json:"consoleOrigin"`
	}
	raw, err = os.ReadFile(anishared.MaterialPath(rt, "ani/charts/ani-session-gateway/values.yaml"))
	if err != nil {
		return err
	}
	if err = yaml.Unmarshal(raw, &session); err != nil {
		return err
	}
	if configured := a.KubeConf.Cluster.ANI.Public.SessionWebSocketURL; configured != "" {
		session.PublicWebSocketURL = configured
	}
	if configured := a.KubeConf.Cluster.ANI.Public.ConsoleURL; configured != "" {
		session.ConsoleOrigin = configured
	}
	if session.PublicWebSocketURL == "" || session.ConsoleOrigin == "" || strings.Contains(strings.ToLower(session.PublicWebSocketURL), ".invalid") || strings.Contains(strings.ToLower(session.ConsoleOrigin), ".invalid") {
		return fmt.Errorf("configure the Session Gateway public URL and Console origin")
	}
	modeldevValues, err := animodeldev.ModelDevChartValues(rt)
	if err != nil {
		return err
	}
	modeldevRaw, err := yaml.Marshal(modeldevValues)
	if err != nil {
		return err
	}
	var modeldev struct {
		Resource struct {
			Endpoint string `json:"endpoint"`
		} `json:"resource"`
		KFP struct {
			CA struct {
				Namespace string `json:"namespace"`
				ConfigMap string `json:"configMap"`
			} `json:"ca"`
		} `json:"kfp"`
		Storage struct {
			Buckets struct {
				Input       string `json:"input"`
				Publication string `json:"publication"`
				Model       string `json:"model"`
				Artifact    string `json:"artifact"`
			} `json:"buckets"`
		} `json:"storage"`
	}
	if err = yaml.Unmarshal(modeldevRaw, &modeldev); err != nil {
		return fmt.Errorf("read ModelDev values: %w", err)
	}
	plan, err := animodeldev.ReadModelDevImagePlan(rt, a.KubeConf.Cluster.ANI.Public.HarborURL)
	if err != nil {
		return err
	}
	if err := animodeldev.CheckModelDevOfflineImages(indexBytes, plan); err != nil {
		return err
	}
	_, resourcePort, err := net.SplitHostPort(modeldev.Resource.Endpoint)
	if err != nil || !resource.ImageRuntime.Enabled || resourcePort != fmt.Sprint(resource.ImageRuntime.Port) {
		return fmt.Errorf("ModelDev Resource endpoint must use the enabled Resource image runtime port")
	}
	if modeldev.KFP.CA.Namespace != "kubeflow" || modeldev.KFP.CA.ConfigMap != "ani-kfp-ca" {
		return fmt.Errorf("ModelDev KFP CA must reference the CA ConfigMap prepared by KFP")
	}
	for _, item := range []struct {
		path   string
		fields []string
	}{
		{"ani/charts/ani-inference/values.yaml", []string{"REPLACE_WITH_GATEWAY"}},
		{"ani/charts/ani-governance/values.yaml", []string{"REPLACE_WITH_CONSOLE", "REPLACE_WITH_BOSS", "REPLACE_WITH_GATEWAY"}},
	} {
		raw, err = os.ReadFile(anishared.MaterialPath(rt, item.path))
		if err != nil {
			return err
		}
		for _, placeholder := range item.fields {
			if placeholder == "REPLACE_WITH_GATEWAY" && gateway != "" {
				continue
			}
			if placeholder == "REPLACE_WITH_CONSOLE" && a.KubeConf.Cluster.ANI.Public.ConsoleURL != "" {
				continue
			}
			if placeholder == "REPLACE_WITH_BOSS" && a.KubeConf.Cluster.ANI.Public.BossURL != "" {
				continue
			}
			if strings.Contains(string(raw), placeholder) {
				return fmt.Errorf("configure %s in %s", placeholder, item.path)
			}
		}
	}
	return nil
}

// Inspect YAML values, not raw syntax or comments, for the site's placeholders.
func ContainsSitePlaceholder(value interface{}) bool {
	switch v := value.(type) {
	case string:
		start := strings.IndexByte(v, '<')
		return start >= 0 && strings.IndexByte(v[start+1:], '>') >= 0
	case map[string]interface{}:
		for _, child := range v {
			if ContainsSitePlaceholder(child) {
				return true
			}
		}
	case []interface{}:
		for _, child := range v {
			if ContainsSitePlaceholder(child) {
				return true
			}
		}
	}
	return false
}
