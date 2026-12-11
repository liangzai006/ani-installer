package webui

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/config/templates"
)

// The original YAML is kept verbatim. Decoding checks its structure without
// dropping fields that are not represented by the Web form.
func checkConfig(raw string) error {
	decoder := yaml.NewDecoder(bytes.NewBufferString(raw))
	var doc struct {
		APIVersion string `yaml:"apiVersion"`
		Kind       string `yaml:"kind"`
		Metadata   struct {
			Name string `yaml:"name"`
		} `yaml:"metadata"`
		Spec api.ClusterSpec `yaml:"spec"`
	}
	if err := decoder.Decode(&doc); err != nil {
		return fmt.Errorf("配置 YAML 无效：%w", err)
	}
	if doc.APIVersion != "kubekey.kubesphere.io/v1alpha2" || doc.Kind != "Cluster" {
		return fmt.Errorf("请使用 KK 原生 kubekey.kubesphere.io/v1alpha2 Cluster 配置")
	}
	if doc.Metadata.Name == "" {
		return fmt.Errorf("请填写集群名称 metadata.name")
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("请导入单份 Cluster 配置")
	}
	return nil
}

func defaultConfig() (string, error) {
	raw, err := templates.GenerateCluster(&templates.Options{Name: "ani", KubeVersion: api.DefaultKubeVersion, ContainerManager: "containerd"})
	if err != nil {
		return "", err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		return "", err
	}
	spec := yamlField(doc.Content[0], "spec")
	_ = yamlField(yamlField(spec, "controlPlaneEndpoint"), "internalLoadbalancer").Encode(api.Haproxy)
	// Start with an empty inventory, rather than usable-looking example nodes
	// and the sample SSH password from create config.
	_ = yamlField(spec, "hosts").Encode([]any{})
	_ = yamlField(spec, "roleGroups").Encode(map[string][]string{"etcd": {}, "control-plane": {}, "worker": {}, "registry": {}})
	_ = yamlField(yamlField(yamlField(spec, "storage"), "ceph"), "nodes").Encode([]any{})
	network := yamlField(spec, "network")
	kcn := yamlField(network, "kcn")
	_ = yamlField(kcn, "managementInterface").Encode("")
	_ = yamlField(kcn, "encapNetworks").Encode([]string{})
	_ = yamlField(kcn, "intranetNetworks").Encode([]string{
		yamlField(network, "kubePodsCIDR").Value,
		yamlField(network, "kubeServiceCIDR").Value,
	})
	_ = yamlField(yamlField(spec, "dns"), "dnsEtcHosts").Encode("")
	registry := yamlField(spec, "registry")
	_ = yamlField(registry, "auths").Encode(map[string]map[string]string{
		yamlField(registry, "privateRegistry").Value: {"username": "admin", "password": "Harbor12345"},
	})
	var out bytes.Buffer
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(&doc); err != nil {
		return "", err
	}
	return out.String(), nil
}

func yamlField(node *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	value := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
	return value
}

func writePrivate(path string, content []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".write-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(content); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
