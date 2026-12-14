/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package modeldev

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/containers/image/v5/transports/alltransports"
	"github.com/containers/image/v5/types"
	reference "github.com/docker/distribution/reference"
	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/registry"
	digest "github.com/opencontainers/go-digest"
)

var ModelDevWorkDir = filepath.Join(common.TmpDir, "ani-modeldev")

var ResolveImageDigest = func(ctx context.Context, image string, auth *registry.DockerRegistryEntry) (string, error) {
	ref, err := alltransports.ParseImageName("docker://" + image)
	if err != nil {
		return "", err
	}
	sysCtx := &types.SystemContext{
		DockerCertPath:              auth.CertsPath,
		DockerInsecureSkipTLSVerify: types.NewOptionalBool(auth.SkipTLSVerify),
		DockerAuthConfig:            &types.DockerAuthConfig{Username: auth.Username, Password: auth.Password},
	}
	src, err := ref.NewImageSource(ctx, sysCtx)
	if err != nil {
		return "", err
	}
	defer src.Close()
	manifest, _, err := src.GetManifest(ctx, nil)
	if err != nil {
		return "", err
	}
	return digest.FromBytes(manifest).String(), nil
}

func resolveModelDevRegistryImage(conf *common.KubeConf, source string) (image anishared.ModelDevImage, err error) {
	reg := conf.Cluster.Registry
	image.Source = source
	image.Tag, err = BootstrapModelDevImage(reg.PrivateRegistry, source, reg.NamespaceRewrite)
	if err != nil {
		return image, err
	}
	if reg.NamespaceOverride != "" {
		image.Tag = reg.PrivateRegistry + "/" + reg.NamespaceOverride + "/" + path.Base(image.Tag)
	}
	auth := registry.DockerRegistryAuthEntries(reg.Auths)[reg.GetHost()]
	if auth == nil {
		auth = &registry.DockerRegistryEntry{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	actual, err := ResolveImageDigest(ctx, image.Tag, auth)
	if err != nil {
		return image, err
	}
	name, err := reference.ParseNormalizedNamed(image.Tag)
	if err != nil {
		return image, err
	}
	image.Target = reference.TrimNamed(name).String() + "@" + actual
	return image, nil
}

// Argo and the ModelDev admission webhook must use the same pinned executor.
func ResolveArgoExecutor(rt connector.Runtime, conf *common.KubeConf) (string, error) {
	_, _, executor, err := anishared.ReadKFPImages(rt)
	if err != nil {
		return "", err
	}
	argo, err := resolveModelDevRegistryImage(conf, executor)
	if err != nil {
		return "", fmt.Errorf("resolve KFP argoexec: %w", err)
	}
	return argo.Target, nil
}

func ModelDevShell(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }

func WriteModelDevData(name string, data []byte) error {
	if err := os.MkdirAll(ModelDevWorkDir, 0700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(ModelDevWorkDir, name), data, 0600)
}

func WriteModelDevJSON(name string, value interface{}) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return WriteModelDevData(name, data)
}

func RunModelDevTools(rt connector.Runtime, tools ...string) error {
	for _, tool := range tools {
		command := "bash " + ModelDevShell(filepath.Join(ModelDevWorkDir, tool)) + " " + ModelDevShell(filepath.Join(ModelDevWorkDir, "parameters.sh"))
		switch tool {
		case "install-native-policies.sh":
			command += " " + ModelDevShell(filepath.Join(ModelDevWorkDir, "native-policy-input.json"))
		}
		if _, err := anishared.NewLocalRunner(rt).Cmd(command, true); err != nil {
			return fmt.Errorf("ModelDev %s: %w", tool, err)
		}
	}
	return nil
}

type PrepareModelDevRuntime struct{ common.KubeAction }

func (a *PrepareModelDevRuntime) Execute(rt connector.Runtime) error {
	values, err := ModelDevChartValues(rt)
	if err != nil {
		return err
	}
	item, ok := a.ModuleCache.Get("modeldev-images")
	if !ok {
		return fmt.Errorf("ModelDev images were not prepared")
	}
	plan := item.(*ModelDevImagePlan)
	item, ok = a.ModuleCache.Get("modeldev-storage")
	if !ok {
		return fmt.Errorf("ModelDev storage was not prepared")
	}
	storage := item.(ModelDevStorage)
	registrations := map[string]ModelDevRegistration{}
	for _, device := range []string{"cpu", "gpu"} {
		item, ok := a.ModuleCache.Get("modeldev-registration-" + device)
		if !ok {
			return fmt.Errorf("ModelDev %s image was not registered", device)
		}
		registrations[device] = item.(ModelDevRegistration)
	}
	if err := ResolveModelDevValues(rt, values, plan, &storage, registrations); err != nil {
		return err
	}
	// Regenerate this site's immutable compiler outputs.
	outputs := []string{"sealed", "compile", "build.json"}
	cleanup := "rm -rf --"
	for _, output := range outputs {
		cleanup += " " + ModelDevShell(filepath.Join(ModelDevWorkDir, output))
	}
	if _, err := anishared.NewLocalRunner(rt).Cmd(cleanup, false); err != nil {
		return err
	}
	if identity := anishared.CachedClusterIdentity(a.PipelineCache); identity != nil {
		values["clusterID"] = identity.ClusterID
	}
	assets := anishared.MaterialPath(rt, "ani/modeldev")
	if _, err := anishared.NewLocalRunner(rt).Cmd("mkdir -p "+ModelDevShell(ModelDevWorkDir)+" && cp -a -- "+ModelDevShell(assets+"/.")+" "+ModelDevShell(ModelDevWorkDir), false); err != nil {
		return err
	}
	if _, err := anishared.NewLocalRunner(rt).Cmd("chmod 0700 "+ModelDevShell(ModelDevWorkDir), false); err != nil {
		return err
	}
	referenceManifest, err := os.ReadFile(anishared.MaterialPath(rt, "ani/charts/ani-modeldev/files/materials/manifest.json"))
	if err != nil {
		return err
	}
	if err := WriteModelDevData("reference-manifest.json", referenceManifest); err != nil {
		return err
	}
	images := map[string]string{}
	mirrors := map[string]interface{}{}
	for key, image := range plan.Images {
		images[key] = image.Target
		name, err := reference.ParseNormalizedNamed(image.Target)
		if err != nil {
			return err
		}
		mirrors[strings.ReplaceAll(key, "-", "_")] = map[string]string{"source": image.Source, "reference": image.Target, "manifest_digest": name.(reference.Canonical).Digest().String()}
	}
	images["argoexec"], err = ResolveArgoExecutor(rt, a.KubeConf)
	if err != nil {
		return err
	}
	values["kfp"].(map[string]interface{})["argoexecImage"] = images["argoexec"]
	prerequisites := map[string]interface{}{}
	for _, path := range [][]string{
		{"clusterID"}, {"images", "service"}, {"images", "webhook"}, {"images", "step"},
		{"datasetImport", "image"}, {"registry", "authority"}, {"registry", "project"},
		{"kfp", "driverImage"}, {"kfp", "launcherImage"}, {"kfp", "argoexecImage"},
		{"training", "cpu", "image"}, {"training", "cpu", "imageID"}, {"training", "cpu", "imageVersion"},
		{"training", "gpu", "image"}, {"training", "gpu", "imageID"}, {"training", "gpu", "imageVersion"},
		{"storage", "buckets"}, {"storage", "artifactIsolationEvidenceSHA256"},
	} {
		var value interface{} = values
		for _, key := range path {
			value = value.(map[string]interface{})[key]
		}
		anishared.SetClusterValue(prerequisites, value, path...)
	}
	if err := WriteModelDevJSON("prerequisites.json", prerequisites); err != nil {
		return err
	}
	inputs := map[string]interface{}{
		"image-references.json": images,
		"mirrored-images.json":  mirrors,
		"business-storage.json": map[string]interface{}{"connection_id": values["storage"].(map[string]interface{})["connectionID"], "credential_reference": values["storage"].(map[string]interface{})["credentialReference"], "input_bucket": storage.Input, "publication_bucket": storage.Publication, "model_bucket": storage.Model},
		"artifact-storage.json": map[string]string{"bucket": storage.Artifact, "isolation_evidence_sha256": storage.Evidence},
	}
	for device, registered := range registrations {
		inputs["training_"+device+".json"] = map[string]string{"ID": registered.ID, "Version": registered.Version, "ResolvedReference": registered.Image}
	}
	for name, value := range inputs {
		if err := WriteModelDevJSON(name, value); err != nil {
			return err
		}
	}
	if _, err := anishared.NewLocalRunner(rt).Cmd("mkdir -p "+ModelDevShell(filepath.Join(ModelDevWorkDir, "image-registrations")), false); err != nil {
		return err
	}
	for _, device := range []string{"cpu", "gpu"} {
		if _, err := anishared.NewLocalRunner(rt).Cmd("mv "+ModelDevShell(filepath.Join(ModelDevWorkDir, "training_"+device+".json"))+" "+ModelDevShell(filepath.Join(ModelDevWorkDir, "image-registrations/training_"+device+".json")), false); err != nil {
			return err
		}
	}
	var source struct{ Commit, Tree string }
	data, err := os.ReadFile(filepath.Join(assets, "source.json"))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &source); err != nil {
		return err
	}
	dataset, err := json.Marshal(values["datasetImport"])
	if err != nil {
		return err
	}
	a.ModuleCache.Set("modeldev-compiler-env", map[string]string{
		"ANI_HARBOR_ADDRESS": plan.Authority, "ANI_HARBOR_PROJECT": plan.Project,
		"ANI_MODELDEV_SOURCE_COMMIT": source.Commit, "ANI_MODELDEV_SOURCE_TREE": source.Tree,
		"ANI_WORKSPACE_STORAGE_CLASS": fmt.Sprint(values["workspace"].(map[string]interface{})["storageClass"]),
		"ANI_WORKSPACE_ACCESS_MODE":   fmt.Sprint(values["workspace"].(map[string]interface{})["accessMode"]),
		"ANI_KFP_ENDPOINT":            fmt.Sprint(values["kfp"].(map[string]interface{})["endpoint"]),
	})
	env := map[string]string{
		"ANI_WORK_DIR": ModelDevWorkDir, "ANI_COMMON_WORK_DIR": ModelDevWorkDir, "ANI_NAMESPACE": "ani-system",
		"ANI_NETWORK_STACK": a.KubeConf.Cluster.Network.Plugin, "ANI_CLUSTER_ID": fmt.Sprint(values["clusterID"]),
		"ANI_MAX_CONTENT_BYTES": fmt.Sprint(values["model"].(map[string]interface{})["maxContentBytes"]),
		"ANI_RUSTFS_NAMESPACE":  "ani-platform", "ANI_RUSTFS_SERVICE": "ani-rustfs-svc", "ANI_RUSTFS_CA": "ani-rustfs-ca",
		"ANI_MODEL_S3_ENDPOINT": fmt.Sprint(values["storage"].(map[string]interface{})["endpoint"]),
		"ANI_ISSUER":            "ani-ca", "ANI_DATASET_IMPORT_CONFIG": string(dataset),
	}
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var parameters strings.Builder
	for _, key := range keys {
		fmt.Fprintf(&parameters, "export %s=%s\n", key, ModelDevShell(env[key]))
	}
	if err := WriteModelDevData("parameters.sh", []byte(parameters.String())); err != nil {
		return err
	}
	if err := WriteModelDevData("common.sh", []byte("KUBE=(kubectl)\n")); err != nil {
		return err
	}
	return InstallModelDevPrerequisites(rt, a.KubeConf)
}

type PrepareModelDevPolicies struct{ common.KubeAction }

func (a *PrepareModelDevPolicies) Execute(rt connector.Runtime) error {
	if err := RunModelDevTools(rt, "prepare-kfp-rbac.sh", "prepare-native-policy-input.sh", "install-native-policies.sh"); err != nil {
		return err
	}
	_, err := anishared.NewLocalRunner(rt).Cmd("kubectl apply -f "+ModelDevShell(filepath.Join(ModelDevWorkDir, "bootstrap-rbac.json")), true)
	return err
}

type CompileModelDevPipelines struct{ common.KubeAction }

func (a *CompileModelDevPipelines) Execute(rt connector.Runtime) error {
	if err := RunModelDevTools(rt, "prepare-runtime-capabilities.sh"); err != nil {
		return err
	}
	value, ok := a.ModuleCache.Get("modeldev-compiler-env")
	if !ok {
		return fmt.Errorf("ModelDev compiler inputs were not prepared")
	}
	return compileModelDevMaterials(rt, a.KubeConf, value.(map[string]string))
}

type PrepareModelDevMaterials struct{ common.KubeAction }

func (a *PrepareModelDevMaterials) Execute(rt connector.Runtime) error {
	return RunModelDevTools(rt, "environment/install-materials-configmap.sh", "environment/prepare-webhook.sh")
}

type InstallModelDevWebhook struct{ common.KubeAction }

func (a *InstallModelDevWebhook) Execute(rt connector.Runtime) error {
	chart := anishared.MaterialPath(rt, "ani/charts/ani-modeldev-webhook")
	installed, err := ModelDevReleaseValues(rt, "ani-modeldev-webhook")
	if err != nil {
		return err
	}
	registration, _ := installed["registration"].(map[string]interface{})
	options, err := ModelDevInstallOptions("webhook-install.json")
	if err != nil {
		return err
	}
	command := "helm upgrade --install ani-modeldev-webhook " + ModelDevShell(chart) + " --namespace ani-system --reuse-values" + options + " --wait --timeout 10m"
	if registration["enabled"] != true {
		if _, err := anishared.NewLocalRunner(rt).Cmd(command+" --set registration.enabled=false", true); err != nil {
			return err
		}
	}
	if _, err := anishared.NewLocalRunner(rt).Cmd(command+" --set registration.enabled=true", true); err != nil {
		return err
	}
	// Bootstrap references include the serving CA injected by cert-manager.
	_, err = anishared.NewLocalRunner(rt).Cmd("kubectl wait mutatingwebhookconfiguration/ani-modeldev-webhook --for=jsonpath='{.webhooks[0].clientConfig.caBundle}' --timeout=120s", true)
	return err
}

type PrepareModelDevPlatform struct{ common.KubeAction }

func (a *PrepareModelDevPlatform) Execute(rt connector.Runtime) error {
	resources := "clusterrole/modeldev-runtime-v1 clusterrole/modeldev-step-v1 clusterrole/modeldev-webhook-read-v1 clusterrole/modeldev-kfp-api-v1 clusterrole/modeldev-kfp-access-v1 " +
		"validatingadmissionpolicy/modeldev-bootstrap-v1 validatingadmissionpolicy/modeldev-environment-config-v1 validatingadmissionpolicy/modeldev-workload-guard-v1 validatingadmissionpolicy/modeldev-workspace-v1 " +
		"validatingadmissionpolicybinding/modeldev-bootstrap-v1-binding validatingadmissionpolicybinding/modeldev-environment-config-v1-binding validatingadmissionpolicybinding/modeldev-workload-guard-v1-binding validatingadmissionpolicybinding/modeldev-workspace-v1-binding mutatingwebhookconfiguration/ani-modeldev-webhook"
	objects, err := anishared.NewLocalRunner(rt).Cmd("kubectl get "+resources+" -o json", false)
	if err != nil {
		return err
	}
	var bootstrap bytes.Buffer
	if err := ModelDevBootstrapReceipts(strings.NewReader(objects), &bootstrap); err != nil {
		return err
	}
	if err := WriteModelDevData("bootstrap.json", bootstrap.Bytes()); err != nil {
		return err
	}
	return RunModelDevTools(rt, "environment/prepare-platform-inputs.sh", "environment/install-platform-configmap.sh", "environment/prepare-service-inputs.sh", "environment/install-service-config.sh")
}
