package webinstaller

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"gopkg.in/yaml.v3"
)

const maskedValue = "[REDACTED]"

type configForm struct {
	YAML     string           `json:"yaml"`
	Artifact string           `json:"artifact"`
	Ports    map[string][]int `json:"ports,omitempty"`
}

type Draft struct {
	configForm
	StorageMode        string `json:"storageMode"`
	InitializeRegistry bool   `json:"initializeRegistry"`
}

func sensitiveKey(s string) bool {
	s = strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(s, "_", ""), "-", ""))
	return strings.Contains(s, "password") || strings.Contains(s, "privatekey") && !strings.Contains(s, "path") || strings.Contains(s, "token") || strings.Contains(s, "certificatekey") || strings.Contains(s, "secret") || s == "dsn" || s == "authorization"
}
func scrubYAML(raw string) (string, error) {
	cfg, err := ParseConfig([]byte(raw))
	if err != nil {
		return "", err
	}
	r := newRedactor(cfg)
	var doc yaml.Node
	if err = yaml.Unmarshal([]byte(raw), &doc); err != nil {
		return "", err
	}
	var walk func(*yaml.Node, bool)
	walk = func(n *yaml.Node, secret bool) {
		n.HeadComment = ""
		n.LineComment = ""
		n.FootComment = ""
		if n.Kind == yaml.ScalarNode {
			if secret && n.Value != "" {
				n.Value = maskedValue
				n.Tag = "!!str"
			} else {
				v := r.line(n.Value)
				if v != n.Value {
					n.Value = maskedValue
					n.Tag = "!!str"
				}
			}
			return
		}
		if n.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(n.Content); i += 2 {
				walk(n.Content[i], false)
				walk(n.Content[i+1], secret || sensitiveKey(n.Content[i].Value))
			}
			return
		}
		for _, c := range n.Content {
			walk(c, secret)
		}
	}
	walk(&doc, false)
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err = enc.Encode(&doc); err != nil {
		return "", err
	}
	if err = enc.Close(); err != nil {
		return "", err
	}
	return out.String(), nil
}
func mergeMasked(newYAML, oldYAML string) (string, error) {
	var current, old yaml.Node
	if err := yaml.Unmarshal([]byte(newYAML), &current); err != nil {
		return "", err
	}
	if oldYAML != "" {
		if err := yaml.Unmarshal([]byte(oldYAML), &old); err != nil {
			return "", err
		}
	}
	var previousHosts *yaml.Node
	if len(old.Content) > 0 {
		previousHosts = mappingField(mappingField(old.Content[0], "spec"), "hosts")
	}
	var merge func(*yaml.Node, *yaml.Node) error
	merge = func(n, prev *yaml.Node) error {
		if n.Kind == yaml.ScalarNode && n.Value == maskedValue {
			if prev == nil || prev.Kind != yaml.ScalarNode {
				return fmt.Errorf("credential must be supplied")
			}
			*n = *prev
			return nil
		}
		if n.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(n.Content); i += 2 {
				v := mappingField(prev, n.Content[i].Value)
				if err := merge(n.Content[i+1], v); err != nil {
					return err
				}
			}
			return nil
		}
		if n.Kind == yaml.SequenceNode {
			for i, item := range n.Content {
				var v *yaml.Node
				if prev != nil && prev.Kind == yaml.SequenceNode {
					name := nodeName(item)
					if name != "" {
						for _, candidate := range prev.Content {
							if nodeName(candidate) == name {
								v = candidate
								break
							}
						}
						if v == nil && prev == previousHosts {
							v = previousHostByAddress(item, prev)
						}
					} else if i < len(prev.Content) {
						v = prev.Content[i]
					}
				}
				if err := merge(item, v); err != nil {
					return err
				}
			}
			return nil
		}
		for i, item := range n.Content {
			var p *yaml.Node
			if prev != nil && i < len(prev.Content) {
				p = prev.Content[i]
			}
			if err := merge(item, p); err != nil {
				return err
			}
		}
		return nil
	}
	if err := merge(&current, &old); err != nil {
		return "", err
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&current); err != nil {
		return "", err
	}
	if err := enc.Close(); err != nil {
		return "", err
	}
	return out.String(), nil
}
func mappingField(n *yaml.Node, key string) *yaml.Node {
	if n != nil && n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == key {
				return n.Content[i+1]
			}
		}
	}
	return nil
}

func nodeName(n *yaml.Node) string {
	if name := mappingField(n, "name"); name != nil {
		return name.Value
	}
	return ""
}

// When only a node's inventory name changes, its established SSH target can
// still identify the saved credentials. Ambiguous targets require fresh input.
func previousHostByAddress(item, hosts *yaml.Node) *yaml.Node {
	var edited api.HostCfg
	if err := item.Decode(&edited); err != nil {
		return nil
	}
	var match *yaml.Node
	for _, candidate := range hosts.Content {
		var old api.HostCfg
		if err := candidate.Decode(&old); err != nil || !sameSSHTarget(edited, old) {
			continue
		}
		if match != nil {
			return nil
		}
		match = candidate
	}
	return match
}

func sameSSHTarget(a, b api.HostCfg) bool {
	pair := api.SetDefaultHostsCfg(&api.ClusterSpec{Hosts: []api.HostCfg{a, b}})
	return pair[0].Address != "" && pair[0].Address == pair[1].Address &&
		pair[0].Port == pair[1].Port && pair[0].User == pair[1].User
}

func readDraft(dir string) (Draft, error) {
	var d Draft
	raw, err := os.ReadFile(filepath.Join(dir, ".ani-web", "draft.json"))
	if err != nil {
		return d, err
	}
	err = json.Unmarshal(raw, &d)
	return d, err
}
func atomicPrivateFile(filename string, data []byte) error {
	dir := filepath.Dir(filename)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".draft-*")
	if err != nil {
		return err
	}
	name := file.Name()
	defer os.Remove(name)
	if err = file.Chmod(0600); err != nil {
		file.Close()
		return err
	}
	if _, err = file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err = file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	if err = os.Rename(name, filename); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
func saveDraft(dir string, d Draft) error {
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return atomicPrivateFile(filepath.Join(dir, ".ani-web", "draft.json"), b)
}
