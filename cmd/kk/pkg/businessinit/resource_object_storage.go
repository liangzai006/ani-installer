package businessinit

import (
	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"
)

// ApplyResourceConfig uses the same site overrides for preparation and Helm.
func ApplyResourceConfig(values map[string]interface{}, site api.ANIConfig) {
	governance := resourceConfigMap(values, "governance")
	if site.Resource.TenantNamespaces != nil {
		governance["tenantNamespaces"] = site.Resource.TenantNamespaces
	}
	if site.Resource.MediaNamespaces != nil {
		governance["mediaNamespaces"] = site.Resource.MediaNamespaces
	}
	if enabled := site.Resource.Instance.Enabled; enabled != nil {
		governance["instanceEnabled"] = *enabled
	}
	if enabled := site.Resource.VM.Enabled; enabled != nil {
		governance["vmEnabled"] = *enabled
	}
	runtime := resourceConfigMap(values, "runtime")
	vm := resourceConfigMap(resourceConfigMap(runtime, "vm"), "Service")
	if servers := site.Resource.VM.DefaultDNSServers; servers != nil {
		vm["DefaultDNSServers"] = servers
	}
	if class := site.Resource.VM.MediaStorageClass; class != "" {
		vm["MediaStorageClass"] = class
	}
	if origin := site.Resource.VM.ImageUpload.ExternalUploadOrigin; origin != "" {
		resourceConfigMap(vm, "ImageUpload")["ExternalUploadOrigin"] = origin
	}
}

func resourceConfigMap(parent map[string]interface{}, key string) map[string]interface{} {
	child, ok := parent[key].(map[string]interface{})
	if !ok {
		child = map[string]interface{}{}
		parent[key] = child
	}
	return child
}

// The component Hook supplies credentials and CA. Preparation only carries
// installed object-storage configuration forward with the runtime identity.
func preserveResourceObjectStorage(settings *resourceSettings, stored *corev1.Secret) error {
	if stored == nil || len(stored.Data["config.yaml"]) == 0 {
		return nil
	}
	var previous map[string]interface{}
	if err := yaml.Unmarshal(stored.Data["config.yaml"], &previous); err != nil {
		return err
	}
	if original, ok := previous["object_storage"].(map[string]interface{}); ok {
		settings.Configuration["object_storage"] = original
	}
	return nil
}
