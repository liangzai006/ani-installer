package webinstaller

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"gopkg.in/yaml.v3"
	k8syaml "sigs.k8s.io/yaml"
)

type Config struct {
	Cluster api.Cluster
	YAML    []byte
	SHA256  string
}

// ParseConfig validates a single native Cluster document without changing it.
func ParseConfig(raw []byte) (*Config, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	var node yaml.Node
	if err := decoder.Decode(&node); err != nil {
		return nil, fmt.Errorf("invalid Cluster YAML: %w", err)
	}
	var doc struct {
		APIVersion string `yaml:"apiVersion"`
		Kind       string `yaml:"kind"`
		Metadata   struct {
			Name string `yaml:"name"`
		} `yaml:"metadata"`
		Spec api.ClusterSpec `yaml:"spec"`
	}
	if err := node.Decode(&doc); err != nil {
		return nil, fmt.Errorf("invalid Cluster: %w", err)
	}
	if doc.APIVersion != "kubekey.kubesphere.io/v1alpha2" || doc.Kind != "Cluster" || doc.Metadata.Name == "" {
		return nil, fmt.Errorf("expected a named kubekey.kubesphere.io/v1alpha2 Cluster")
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("expected one Cluster document")
	}
	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(2)
	if err := encoder.Encode(&node); err != nil {
		return nil, err
	}
	if err := encoder.Close(); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(buf.Bytes())
	var cluster api.Cluster
	if err := k8syaml.Unmarshal(buf.Bytes(), &cluster); err != nil {
		return nil, fmt.Errorf("invalid Cluster configuration: %w", err)
	}
	return &Config{Cluster: cluster, YAML: buf.Bytes(), SHA256: hex.EncodeToString(sum[:])}, nil
}
