/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package businessinit

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"regexp"
	"time"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/harbor"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/aniassets"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/clusteridentity"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"helm.sh/helm/v3/pkg/chart/loader"
	"helm.sh/helm/v3/pkg/chartutil"
	corev1 "k8s.io/api/core/v1"
	apiextv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apiextclient "k8s.io/apiextensions-apiserver/pkg/client/clientset/clientset"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

const resourceBindingAnnotation = "kubekey.kubesphere.io/resource"

type harborAPI struct{ origin, password, ca string }

// PrepareResource derives runtime configuration from the same Helm values and
// persistent service identities and Harbor credentials. Database DSNs are
// supplied later by the component Chart.
func PrepareResource(rt connector.Runtime, harborURL string, vpcCIDRs []string, site ...api.ANIConfig) error {
	chart, err := loader.Load(aniassets.Path(rt, "ani/charts/ani-resource"))
	if err != nil {
		return err
	}
	supplied, err := chartutil.ReadValuesFile(aniassets.Path(rt, "ani/charts/ani-resource/values.yaml"))
	if err != nil {
		return err
	}
	if harborURL != "" {
		runtime, _ := supplied["runtime"].(map[string]interface{})
		configuration, _ := runtime["configuration"].(map[string]interface{})
		image, _ := configuration["image"].(map[string]interface{})
		image["harbor_url"] = harborURL
	}
	if len(vpcCIDRs) > 0 {
		runtime := supplied["runtime"].(map[string]interface{})
		configuration := runtime["configuration"].(map[string]interface{})
		network := configuration["network"].(map[string]interface{})
		var cidrs []interface{}
		for _, cidr := range vpcCIDRs {
			cidrs = append(cidrs, cidr)
		}
		network["vpc_cidr_presets"] = cidrs
	}
	values, err := chartutil.CoalesceValues(chart, supplied)
	if err != nil {
		return err
	}
	if len(site) > 0 {
		ApplyResourceConfig(values, site[0])
	}
	for path, expected := range map[string]interface{}{"governance.enabled": true} {
		actual, err := values.PathValue(path)
		if err != nil || actual != expected {
			return fmt.Errorf("Resource Chart value %s disagrees with its initialization", path)
		}
	}
	if err := chartutil.ValidateAgainstSchema(chart, values); err != nil {
		return err
	}
	cfg, err := clientcmd.BuildConfigFromFlags("", filepath.Join(rt.GetWorkDir(), fmt.Sprintf("config-%s", rt.GetObjName())))
	if err != nil {
		return err
	}
	cfg.Timeout = 15 * time.Second
	client, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return err
	}
	crds, err := apiextclient.NewForConfig(cfg)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := resolveResourceVMStorageClass(ctx, client, values); err != nil {
		return err
	}
	settings, err := parseResourceSettings(values)
	if err != nil {
		return err
	}
	identity, err := clusteridentity.Read(ctx, client)
	if err != nil {
		return err
	}
	if identity != nil {
		compute, _ := values.Table("compute")
		governance, _ := values.Table("governance")
		compute["clusterID"], governance["installationID"] = identity.ClusterID, identity.InstallationID
		for path, key := range map[string]string{
			"runtime.configuration.network": "cluster_id",
			"runtime.configuration.image":   "pull_secret_cluster_id",
			"runtime.instance.Service":      "ClusterID",
			"runtime.vm.Service":            "ClusterID",
		} {
			if section, e := values.Table(path); e == nil {
				if _, exists := section[key]; exists {
					section[key] = identity.ClusterID
				}
			}
		}
		if image, e := values.Table("runtime.configuration.image"); e == nil {
			if _, exists := image["installation_id"]; exists {
				image["installation_id"] = identity.InstallationID
			}
			if callers, ok := image["pull_secret_callers"].([]interface{}); ok {
				for _, entry := range callers {
					if caller, ok := entry.(map[string]interface{}); ok {
						if ids, ok := caller["cluster_ids"].([]interface{}); ok {
							for i, id := range ids {
								if id == settings.ClusterID {
									ids[i] = identity.ClusterID
								}
							}
						}
					}
				}
			}
		}
	}
	if err := checkResourceCRDs(ctx, crds, values); err != nil {
		return err
	}
	if err := checkResourceStorageClasses(ctx, client, values); err != nil {
		return err
	}
	h, err := harbor.NewHarborAPI(ctx, client.CoreV1(), &harbor.HarborConfig{
		Namespace: settings.HarborNamespace, URL: settings.HarborURL,
		TLSSecret: settings.HarborTLSSecret, AdminSecret: settings.HarborAdminSecret,
	})
	if err != nil {
		return err
	}
	h.Username = settings.HarborUsername
	prefix, err := h.RobotNamePrefix(ctx)
	if err != nil {
		return err
	}
	image, err := values.Table("runtime.configuration.image")
	if err != nil {
		return err
	}
	image["robot_name_prefix"] = prefix
	return prepareResourceRuntime(ctx, client, values, &harborAPI{origin: h.Origin, password: h.Password, ca: h.CA})
}

func checkResourceCRDs(ctx context.Context, client apiextclient.Interface, v chartutil.Values) error {
	required := []string{"vpcs.networking.kubercloud.com", "subnets.networking.kubercloud.com"}
	if enabled, _ := v.PathValue("governance.instanceEnabled"); enabled == true {
		required = append(required, "notebooks.kubeflow.org")
	}
	if enabled, _ := v.PathValue("governance.vmEnabled"); enabled == true {
		required = append(required, "virtualmachines.kubevirt.io", "datavolumes.cdi.kubevirt.io")
	}
	for _, name := range required {
		crd, err := client.ApiextensionsV1().CustomResourceDefinitions().Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("Resource requires established CRD %s", name)
		}
		ready := false
		for _, condition := range crd.Status.Conditions {
			ready = ready || condition.Type == apiextv1.Established && condition.Status == apiextv1.ConditionTrue
		}
		if !ready {
			return fmt.Errorf("Resource requires established CRD %s", name)
		}
	}
	return nil
}

// Resource requires a concrete VM storage class in its runtime configuration.
func resolveResourceVMStorageClass(ctx context.Context, client kubernetes.Interface, values chartutil.Values) error {
	service, err := values.Table("runtime.vm.Service")
	if err != nil {
		return err
	}
	if name, _ := service["StorageClass"].(string); name != "" {
		return nil
	}
	classes, err := client.StorageV1().StorageClasses().List(ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("read default storage class: %w", err)
	}
	var selected string
	var newest time.Time
	for _, class := range classes.Items {
		annotations := class.Annotations
		if annotations["storageclass.kubernetes.io/is-default-class"] != "true" && annotations["storageclass.beta.kubernetes.io/is-default-class"] != "true" {
			continue
		}
		created := class.CreationTimestamp.Time
		if selected == "" || created.After(newest) || (created.Equal(newest) && class.Name < selected) {
			selected, newest = class.Name, created
		}
	}
	if selected == "" {
		return fmt.Errorf("Resource VM requires a default storage class")
	}
	service["StorageClass"] = selected
	return nil
}

func checkResourceStorageClasses(ctx context.Context, client kubernetes.Interface, v chartutil.Values) error {
	settings, err := parseResourceSettings(v)
	if err != nil {
		return err
	}
	needed := map[string]bool{}
	if enabled, _ := v.PathValue("governance.instanceEnabled"); enabled == true {
		needed[settings.InstanceStorageClass] = true
	}
	if enabled, _ := v.PathValue("governance.vmEnabled"); enabled == true {
		needed[settings.VMStorageClass] = true
	}
	for name := range needed {
		if _, err := client.StorageV1().StorageClasses().Get(ctx, name, metav1.GetOptions{}); err != nil {
			return fmt.Errorf("Resource requires storage class %s", name)
		}
	}
	return nil
}

var resourceDatabaseName = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

func prepareResourceRuntime(ctx context.Context, client kubernetes.Interface, v chartutil.Values, h *harborAPI) error {
	c, err := parseResourceSettings(v)
	if err != nil {
		return err
	}
	namespace, release := "ani-system", "ani-resource"
	value := func(path string) interface{} { actual, _ := v.PathValue(path); return actual }
	vmUID := ""
	if value("governance.vmEnabled") == true {
		class, err := client.StorageV1().StorageClasses().Get(ctx, c.VMStorageClass, metav1.GetOptions{})
		if err != nil || class.UID == "" {
			return fmt.Errorf("Resource VM requires the declared storage class UID")
		}
		vmUID = string(class.UID)
	}
	// Site settings can change without rotating persistent signing/encryption
	// keys. Bind only identity and source references, not all business values.
	configuration, _ := json.Marshal([]interface{}{namespace, release, c.InstallationID, c.RuntimeSecret, c.ComputeSecret, c.NetworkSecret, c.ImageSecret, c.HarborNamespace, c.HarborAdminSecret, c.HarborTLSSecret, c.HarborURL, c.HarborUsername, c.PlatformProject, vmUID})
	binding := fmt.Sprintf("%x", sha256.Sum256(configuration))
	secrets := client.CoreV1().Secrets(namespace)
	stored, secretErr := secrets.Get(ctx, c.RuntimeSecret, metav1.GetOptions{})
	if secretErr != nil && !apierrors.IsNotFound(secretErr) {
		return fmt.Errorf("read Resource runtime Secret")
	}
	markerName := c.RuntimeSecret + "-binding"
	marker, markerErr := client.CoreV1().ConfigMaps(namespace).Get(ctx, markerName, metav1.GetOptions{})
	if markerErr != nil && !apierrors.IsNotFound(markerErr) {
		return fmt.Errorf("read Resource runtime binding")
	}
	if apierrors.IsNotFound(secretErr) {
		if markerErr == nil {
			return fmt.Errorf("Resource runtime Secret was deleted; restore its persistent keys")
		}
		deployment, _ := value("fullnameOverride").(string)
		_, err := client.AppsV1().Deployments(namespace).Get(ctx, deployment, metav1.GetOptions{})
		if err == nil || !apierrors.IsNotFound(err) {
			return fmt.Errorf("Resource workload exists or cannot be checked; refusing to regenerate persistent keys")
		}
		stored = &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: c.RuntimeSecret, Namespace: namespace, Annotations: map[string]string{resourceBindingAnnotation: binding}}, Type: corev1.SecretTypeOpaque, Data: map[string][]byte{}}
		_, private, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		stored.Data["instance-signing.key"] = private
		for _, key := range []string{"vm-guest-key", "image-cursor-key", "network-cursor-key", "image-key"} {
			data := make([]byte, 32)
			if _, err := rand.Read(data); err != nil {
				return err
			}
			if key != "vm-guest-key" {
				data = []byte(base64.StdEncoding.EncodeToString(data))
			}
			stored.Data[key] = data
		}
	} else if stored.Type != corev1.SecretTypeOpaque || stored.Annotations[resourceBindingAnnotation] != binding {
		return fmt.Errorf("Resource runtime Secret belongs to a different installation or configuration")
	}
	data := map[string][]byte{}
	for _, key := range []string{"instance-signing.key", "vm-guest-key", "image-cursor-key", "network-cursor-key", "image-key"} {
		data[key] = stored.Data[key]
	}
	private := data["instance-signing.key"]
	if len(private) != 64 || !bytes.Equal(ed25519.NewKeyFromSeed(private[:32]), private) || len(data["vm-guest-key"]) != 32 {
		return fmt.Errorf("Resource persistent signing or guest key is incomplete")
	}
	for _, key := range []string{"image-cursor-key", "network-cursor-key", "image-key"} {
		decoded, err := base64.StdEncoding.DecodeString(string(data[key]))
		if err != nil || len(decoded) != 32 {
			return fmt.Errorf("Resource persistent key is incomplete")
		}
	}
	keyData, err := json.Marshal(data)
	if err != nil {
		return err
	}
	keyDigest := fmt.Sprintf("%x", sha256.Sum256(keyData))
	for key, value := range stored.Data {
		if _, exists := data[key]; !exists {
			data[key] = value
		}
	}
	encode := func(key string, content interface{}) { data[key], _ = json.Marshal(content) }
	encode("image-encryption-keys.json", map[string]interface{}{"active_key_id": "initial", "keys": map[string]string{"initial": string(data["image-key"])}})
	if secretErr == nil && !bytes.Equal(stored.Data["image-encryption-keys.json"], data["image-encryption-keys.json"]) {
		return fmt.Errorf("Resource encryption keyring changed; refusing to overwrite persistent keys")
	}
	data["harbor-password"], data["harbor-ca.crt"] = []byte(h.password), []byte(h.ca)
	server, _ := resourceObject(c.Configuration, "server")
	for _, listener := range []struct{ key, port string }{{"grpc", "service.grpcPort"}, {"admin", "service.adminPort"}} {
		endpoint, err := resourceObject(server, listener.key)
		if err != nil {
			return err
		}
		if endpoint["addr"] == nil || endpoint["addr"] == "" {
			endpoint["addr"] = fmt.Sprintf("0.0.0.0:%v", value(listener.port))
		}
	}
	network, _ := resourceObject(c.Configuration, "network")
	// Database DSNs are supplied by this component's Helm database Hook.
	// Retain the current source while preparing unrelated site configuration.
	if previous := stored.Data["config.yaml"]; len(previous) > 0 {
		var config map[string]interface{}
		if err := json.Unmarshal(previous, &config); err != nil {
			return err
		}
		if oldNetwork, ok := config["network"].(map[string]interface{}); ok {
			network["database_dsn"] = oldNetwork["database_dsn"]
		}
	}
	network["cluster_id"], network["cursor_signing_key"] = c.ClusterID, string(data["network-cursor-key"])
	image, _ := resourceObject(c.Configuration, "image")
	image["installation_id"], image["pull_secret_cluster_id"], image["harbor_url"] = c.InstallationID, c.ClusterID, h.origin
	if value("imageRuntime.enabled") == true {
		if err := allowModelDevImageCaller(image, c.ClusterID); err != nil {
			return err
		}
		if err := allowInferenceImageCaller(image, c.ClusterID); err != nil {
			return err
		}
	}
	instanceService, _ := resourceObject(c.Instance, "Service")
	instanceService["ClusterID"] = c.ClusterID
	if c.Instance["TerminalAddress"] == nil || c.Instance["TerminalAddress"] == "" {
		c.Instance["TerminalAddress"] = fmt.Sprintf("0.0.0.0:%v", value("governance.terminalPort"))
	}
	vmService, _ := resourceObject(c.VM, "Service")
	vmService["ClusterID"], vmService["StorageClassUID"] = c.ClusterID, vmUID
	if vmService["MediaStorageClass"] == nil || vmService["MediaStorageClass"] == "" {
		vmService["MediaStorageClass"] = c.VMStorageClass
	}
	if c.VM["ConsoleAddress"] == nil || c.VM["ConsoleAddress"] == "" {
		c.VM["ConsoleAddress"] = fmt.Sprintf("0.0.0.0:%v", value("governance.terminalPort"))
	}
	if err := preserveResourceObjectStorage(c, stored); err != nil {
		return err
	}
	data["config.yaml"], err = json.Marshal(c.Configuration)
	if err != nil {
		return fmt.Errorf("render Resource configuration")
	}
	encode("instance.json", c.Instance)
	encode("vm.json", c.VM)
	if markerErr == nil && (marker.Annotations[resourceBindingAnnotation] != binding || marker.Data["secretUID"] != string(stored.UID) || marker.Data["keyDigest"] != keyDigest) {
		return fmt.Errorf("Resource runtime binding no longer matches its Secret")
	}
	if secretErr == nil && !reflect.DeepEqual(stored.Data, data) {
		stored.Data = data
		stored, err = secrets.Update(ctx, stored, metav1.UpdateOptions{})
		if err != nil {
			return fmt.Errorf("update Resource runtime configuration")
		}
	}
	if apierrors.IsNotFound(secretErr) {
		stored.Data = data
		stored, secretErr = secrets.Create(ctx, stored, metav1.CreateOptions{})
		if secretErr != nil {
			return fmt.Errorf("persist Resource runtime identity; retry to inspect saved state")
		}
	}
	if stored.UID == "" {
		return fmt.Errorf("Resource runtime Secret has no UID")
	}
	if markerErr == nil {
		return nil
	}
	yes := true
	_, err = client.CoreV1().ConfigMaps(namespace).Create(ctx, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: markerName, Namespace: namespace, Annotations: map[string]string{resourceBindingAnnotation: binding}}, Immutable: &yes, Data: map[string]string{"secretUID": string(stored.UID), "keyDigest": keyDigest}}, metav1.CreateOptions{})
	if err != nil {
		return fmt.Errorf("record Resource persistent identity; retry to inspect durable state")
	}
	return nil
}

// Inference uses its own identity and only requests pull credentials for the
// namespace in which its controller runs.
func allowInferenceImageCaller(image map[string]interface{}, clusterID string) error {
	callers, ok := image["pull_secret_callers"].([]interface{})
	if !ok && image["pull_secret_callers"] != nil {
		return fmt.Errorf("Resource image pull_secret_callers must be a list")
	}
	for _, value := range callers {
		caller, ok := value.(map[string]interface{})
		if !ok {
			return fmt.Errorf("Resource image pull_secret_callers contains an invalid entry")
		}
		if caller["subject"] == "ani-inference-service" {
			ids, idsOK := caller["cluster_ids"].([]interface{})
			namespaces, namespacesOK := caller["namespaces"].([]interface{})
			if !idsOK || len(ids) != 1 || ids[0] != clusterID || !namespacesOK || len(namespaces) != 1 || namespaces[0] != "ani-system" {
				return fmt.Errorf("Resource Inference caller must use the configured cluster ID and namespace")
			}
			return nil
		}
	}
	image["pull_secret_callers"] = append(callers, map[string]interface{}{
		"subject": "ani-inference-service", "cluster_ids": []interface{}{clusterID}, "namespaces": []interface{}{"ani-system"},
	})
	return nil
}

// ModelDev uses its mTLS identity to request a pull secret for this cluster.
// Preserve other configured callers and reject an ambiguous preexisting entry.
func allowModelDevImageCaller(image map[string]interface{}, clusterID string) error {
	callers, ok := image["pull_secret_callers"].([]interface{})
	if !ok && image["pull_secret_callers"] != nil {
		return fmt.Errorf("Resource image pull_secret_callers must be a list")
	}
	for _, value := range callers {
		caller, ok := value.(map[string]interface{})
		if !ok {
			return fmt.Errorf("Resource image pull_secret_callers contains an invalid entry")
		}
		if caller["subject"] == "ani-modeldev-service" {
			ids, ok := caller["cluster_ids"].([]interface{})
			if !ok || len(ids) != 1 || ids[0] != clusterID {
				return fmt.Errorf("Resource ModelDev caller must use the configured cluster ID")
			}
			return nil
		}
	}
	image["pull_secret_callers"] = append(callers, map[string]interface{}{
		"subject": "ani-modeldev-service", "cluster_ids": []interface{}{clusterID},
	})
	return nil
}
