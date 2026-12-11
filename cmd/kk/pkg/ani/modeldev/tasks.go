/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package modeldev

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"helm.sh/helm/v3/pkg/chart/loader"
	"sigs.k8s.io/yaml"
)

func ModelDevChartValues(rt connector.Runtime) (map[string]interface{}, error) {
	chart, err := loader.Load(anishared.MaterialPath(rt, "ani/charts/ani-modeldev"))
	if err != nil {
		return nil, err
	}
	return chart.Values, nil
}

func ModelDevMap(parent map[string]interface{}, key string) (map[string]interface{}, error) {
	value, ok := parent[key].(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("ModelDev %s values missing", key)
	}
	return value, nil
}

type PrepareModelDevStorage struct{ common.KubeAction }

type ModelDevStorage struct{ Input, Publication, Model, Artifact, Evidence string }

func (a *PrepareModelDevStorage) Execute(rt connector.Runtime) error {
	identity := anishared.CachedClusterIdentity(a.PipelineCache)
	installation := ""
	if identity != nil {
		installation = identity.InstallationID
	}
	storageChart := anishared.MaterialPath(rt, "ani/charts/ani-s3-bootstrap")
	storageOptions, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	storageOptions += anishared.HelmStringOption("profile", "modeldev")
	storageOptions += anishared.HelmStringOption("installationID", installation)
	_, err = anishared.NewLocalRunner(rt).Cmd("helm upgrade --install ani-modeldev-storage "+storageChart+" --namespace ani-system --create-namespace"+storageOptions+" --wait --wait-for-jobs --timeout 15m", true)
	if err != nil {
		return err
	}
	facts, err := anishared.PreparationResult(rt, "ani-system", "ani-modeldev-storage")
	if err != nil {
		return err
	}
	var business struct {
		Input       string `json:"input_bucket"`
		Publication string `json:"publication_bucket"`
		Model       string `json:"model_bucket"`
	}
	var artifact struct {
		Bucket   string `json:"bucket"`
		Evidence string `json:"isolation_evidence_sha256"`
	}
	if err := json.Unmarshal([]byte(facts["business-storage.json"]), &business); err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(facts["artifact-storage.json"]), &artifact); err != nil {
		return err
	}
	a.ModuleCache.Set("modeldev-storage", ModelDevStorage{business.Input, business.Publication, business.Model, artifact.Bucket, artifact.Evidence})
	return nil
}

func ResolveModelDevValues(rt connector.Runtime, values map[string]interface{}, plan *ModelDevImagePlan, storage *ModelDevStorage, registrations map[string]ModelDevRegistration) error {
	raw, err := os.ReadFile(anishared.MaterialPath(rt, "ani/charts/ani-resource/values.yaml"))
	if err != nil {
		return err
	}
	var resource struct {
		Compute struct {
			ClusterID string `json:"clusterID"`
		} `json:"compute"`
	}
	if err = yaml.Unmarshal(raw, &resource); err != nil {
		return err
	}
	values["clusterID"] = resource.Compute.ClusterID
	images, err := ModelDevMap(values, "images")
	if err != nil {
		return err
	}
	for _, name := range []string{"service", "webhook", "step"} {
		images[name] = plan.Images[name].Target
	}
	values["datasetImport"].(map[string]interface{})["image"] = plan.Images["importer"].Target
	registry, err := ModelDevMap(values, "registry")
	if err != nil {
		return err
	}
	registry["authority"], registry["project"] = plan.Authority, plan.Project
	kfp, err := ModelDevMap(values, "kfp")
	if err != nil {
		return err
	}
	kfp["driverImage"], kfp["launcherImage"] = plan.Images["driver"].Target, plan.Images["launcher"].Target
	training, err := ModelDevMap(values, "training")
	if err != nil {
		return err
	}
	for _, device := range []string{"cpu", "gpu"} {
		entry, err := ModelDevMap(training, device)
		if err != nil {
			return err
		}
		registered, ok := registrations[device]
		if !ok || registered.Image != plan.Images["training-"+device].Target {
			return fmt.Errorf("ModelDev %s image has not been registered", device)
		}
		entry["image"], entry["imageID"], entry["imageVersion"] = registered.Image, registered.ID, registered.Version
	}
	if storage == nil {
		return fmt.Errorf("ModelDev storage has not been prepared")
	}
	store, err := ModelDevMap(values, "storage")
	if err != nil {
		return err
	}
	buckets, err := ModelDevMap(store, "buckets")
	if err != nil {
		return err
	}
	buckets["input"], buckets["publication"], buckets["model"], buckets["artifact"] = storage.Input, storage.Publication, storage.Model, storage.Artifact
	store["artifactIsolationEvidenceSHA256"] = storage.Evidence
	return nil
}

type InstallModelDev struct{ common.KubeAction }

func BootstrapModelDevImage(host, original string, rewrite *api.NamespaceRewrite) (string, error) {
	return anishared.RegistryImage(host, original, rewrite)
}

func ModelDevReleaseValues(rt connector.Runtime, release string) (map[string]interface{}, error) {
	runner := anishared.NewLocalRunner(rt)
	raw, err := runner.Cmd("helm list --namespace ani-system --all --filter '^"+release+"$' -o json", false)
	if err != nil {
		return nil, err
	}
	var releases []struct{ Name string }
	if err := json.Unmarshal([]byte(raw), &releases); err != nil {
		return nil, err
	}
	if len(releases) == 0 {
		return nil, nil
	}
	raw, err = runner.Cmd("helm get values "+release+" --namespace ani-system -o json", false)
	if err != nil {
		return nil, err
	}
	var values map[string]interface{}
	err = json.Unmarshal([]byte(raw), &values)
	return values, err
}

func ModelDevInstallOptions(file string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(ModelDevWorkDir, file))
	if err != nil {
		return "", err
	}
	var facts map[string]interface{}
	if err := json.Unmarshal(raw, &facts); err != nil {
		return "", err
	}
	return anishared.HelmOverrideOptions(facts)
}

func InstallModelDevPrerequisites(rt connector.Runtime, conf *common.KubeConf) error {
	chart := anishared.MaterialPath(rt, "ani/charts/ani-modeldev")
	installed, err := ModelDevReleaseValues(rt, "ani-modeldev")
	if err != nil {
		return err
	}
	// A prerequisite-only render omits the service. Leave an installed service
	// running until the new configuration and materials are ready.
	if config, _ := installed["configMap"].(string); config == "" {
		options, err := ModelDevInstallOptions("prerequisites.json")
		if err != nil {
			return err
		}
		registryOptions, err := anishared.HelmRegistryOptions(conf, "global.imageRegistry")
		if err != nil {
			return err
		}
		command := "helm upgrade --install ani-modeldev " + ModelDevShell(chart) + " --namespace ani-system --create-namespace" + registryOptions + options + " --wait --wait-for-jobs --timeout 15m"
		if _, err := anishared.NewLocalRunner(rt).Cmd(command, true); err != nil {
			return err
		}
	}
	_, err = anishared.NewLocalRunner(rt).Cmd("kubectl -n ani-system wait certificate/ani-modeldev-server certificate/ani-modeldev-client --for=condition=Ready --timeout=300s", true)
	return err
}

func (a *InstallModelDev) Execute(rt connector.Runtime) error {
	chart := anishared.MaterialPath(rt, "ani/charts/ani-modeldev")
	options, err := ModelDevInstallOptions("service-install.json")
	if err != nil {
		return err
	}
	registryOptions, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	command := "helm upgrade --install ani-modeldev " + ModelDevShell(chart) + " --namespace ani-system --reuse-values" + registryOptions + options + " --wait --wait-for-jobs --timeout 20m"
	if _, err := anishared.NewLocalRunner(rt).Cmd(command, true); err != nil {
		return err
	}
	return os.RemoveAll(ModelDevWorkDir)
}
