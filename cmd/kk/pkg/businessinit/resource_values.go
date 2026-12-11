/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package businessinit

import (
	"encoding/json"
	"fmt"
	"net"
	"regexp"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/container"
	"helm.sh/helm/v3/pkg/chartutil"
	"k8s.io/apimachinery/pkg/util/validation"
)

// resourceSettings is derived from the same Helm values consumed by the
// application. Only Secret references and non-secret configuration live there.
type resourceSettings struct {
	ClusterID, InstallationID, RuntimeSecret, ComputeSecret, NetworkSecret, ImageSecret string
	HarborNamespace, HarborAdminSecret, HarborTLSSecret                                 string
	HarborURL, HarborUsername, PlatformProject                                          string
	InstanceStorageClass, VMStorageClass                                                string
	Configuration, Instance, VM                                                         map[string]interface{}
}

func resourceObject(parent map[string]interface{}, key string) (map[string]interface{}, error) {
	value, ok := parent[key].(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("Resource values require %s as a mapping", key)
	}
	return value, nil
}

func resourceValueString(values chartutil.Values, path string) (string, error) {
	value, err := values.PathValue(path)
	text, ok := value.(string)
	if err != nil || !ok || text == "" {
		return "", fmt.Errorf("Resource values require %s", path)
	}
	return text, nil
}

func parseResourceSettings(values chartutil.Values) (*resourceSettings, error) {
	result := &resourceSettings{}
	for path, destination := range map[string]*string{
		"compute.clusterID":                            &result.ClusterID,
		"governance.runtimeSecret":                     &result.RuntimeSecret,
		"database.runtimeSecret":                       &result.ComputeSecret,
		"runtime.sources.networkSecret":                &result.NetworkSecret,
		"runtime.sources.imageSecret":                  &result.ImageSecret,
		"runtime.sources.harborNamespace":              &result.HarborNamespace,
		"runtime.sources.harborAdminSecret":            &result.HarborAdminSecret,
		"runtime.sources.harborTLSSecret":              &result.HarborTLSSecret,
		"runtime.configuration.image.harbor_url":       &result.HarborURL,
		"runtime.configuration.image.harbor_username":  &result.HarborUsername,
		"runtime.configuration.image.platform_project": &result.PlatformProject,
		"runtime.instance.Service.StorageClass":        &result.InstanceStorageClass,
		"runtime.vm.Service.StorageClass":              &result.VMStorageClass,
	} {
		value, err := resourceValueString(values, path)
		if err != nil {
			return nil, err
		}
		*destination = value
	}
	if !regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`).MatchString(result.ClusterID) || result.ClusterID == "00000000-0000-0000-0000-000000000000" {
		return nil, fmt.Errorf("Resource requires a stable nonzero cluster UUID")
	}
	installationID, _ := values.PathValue("governance.installationID")
	result.InstallationID, _ = installationID.(string)
	if result.InstallationID == "" {
		result.InstallationID = result.ClusterID
	}
	if _, _, err := container.RegistryTrustOrigin(result.HarborURL); err != nil {
		return nil, err
	}
	for path, expected := range map[string]string{
		"runtime.configuration.image.database_dsn_file":       "/run/ani-resource/image-database.dsn",
		"runtime.configuration.image.harbor_ca_file":          "/run/ani-resource/harbor-ca.crt",
		"runtime.configuration.image.harbor_password_file":    "/run/ani-resource/harbor-password",
		"runtime.configuration.image.encryption_keys_file":    "/run/ani-resource/image-encryption-keys.json",
		"runtime.configuration.image.cursor_signing_key_file": "/run/ani-resource/image-cursor-key",
		"runtime.instance.DatabaseDSNFile":                    "/run/ani-resource/database.dsn",
		"runtime.vm.DatabaseDSNFile":                          "/run/ani-resource/database.dsn",
		"runtime.vm.GuestCredentialKeyFile":                   "/run/ani-resource/vm-guest-key",
	} {
		actual, err := values.PathValue(path)
		if err != nil || actual != expected {
			return nil, fmt.Errorf("Resource %s must match its Chart Secret mount", path)
		}
	}
	for _, path := range []string{"runtime.configuration.network.cluster_id", "runtime.configuration.image.pull_secret_cluster_id", "runtime.instance.Service.ClusterID", "runtime.vm.Service.ClusterID"} {
		if actual, err := values.PathValue(path); err == nil && actual != result.ClusterID {
			return nil, fmt.Errorf("Resource %s must match compute.clusterID", path)
		}
	}
	if actual, err := values.PathValue("runtime.configuration.image.installation_id"); err == nil && actual != result.InstallationID {
		return nil, fmt.Errorf("Resource runtime.configuration.image.installation_id must match governance.installationID")
	}
	for _, name := range []string{result.RuntimeSecret, result.ComputeSecret, result.NetworkSecret, result.ImageSecret, result.HarborNamespace, result.HarborAdminSecret, result.HarborTLSSecret, result.InstanceStorageClass, result.VMStorageClass} {
		if len(validation.IsDNS1123Subdomain(name)) != 0 {
			return nil, fmt.Errorf("invalid Resource Secret, namespace or storage class")
		}
	}
	if len(result.RuntimeSecret) > 230 || result.RuntimeSecret == result.ComputeSecret || result.RuntimeSecret == result.NetworkSecret || result.RuntimeSecret == result.ImageSecret || !regexp.MustCompile(`^[a-z][a-z0-9-]{1,46}[a-z0-9]$`).MatchString(result.PlatformProject) {
		return nil, fmt.Errorf("invalid Resource runtime Secret or platform project")
	}
	for path, target := range map[string]*map[string]interface{}{"runtime.configuration": &result.Configuration, "runtime.instance": &result.Instance, "runtime.vm": &result.VM} {
		value, err := values.Table(path)
		if err != nil {
			return nil, fmt.Errorf("missing Resource %s", path)
		}
		data, err := json.Marshal(value)
		if err != nil || json.Unmarshal(data, target) != nil || *target == nil {
			return nil, fmt.Errorf("invalid Resource %s", path)
		}
	}
	network, err := resourceObject(result.Configuration, "network")
	if err != nil {
		return nil, err
	}
	if _, exists := network["database_dsn"]; exists {
		return nil, fmt.Errorf("network database credentials must come from a Secret")
	}
	if _, exists := network["cursor_signing_key"]; exists {
		return nil, fmt.Errorf("network cursor key must come from a Secret")
	}
	image, err := resourceObject(result.Configuration, "image")
	if err != nil {
		return nil, err
	}
	if _, exists := image["harbor_password"]; exists {
		return nil, fmt.Errorf("Harbor password must come from a Secret")
	}
	if image["enabled"] != true {
		return nil, fmt.Errorf("Resource Image must be enabled for platform initialization")
	}
	for _, k := range []string{"server"} {
		if _, err := resourceObject(result.Configuration, k); err != nil {
			return nil, err
		}
	}
	for _, v := range []map[string]interface{}{result.Instance, result.VM} {
		if _, err := resourceObject(v, "Service"); err != nil {
			return nil, err
		}
	}
	if raw, exists := network["vpc_cidr_presets"]; exists {
		values, ok := raw.([]interface{})
		if !ok {
			return nil, fmt.Errorf("Resource VPC CIDRs must be a list")
		}
		for _, v := range values {
			cidr, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("invalid Resource VPC CIDR")
			}
			if _, _, err := net.ParseCIDR(cidr); err != nil {
				return nil, fmt.Errorf("invalid Resource VPC CIDR")
			}
		}
	}
	return result, nil
}
