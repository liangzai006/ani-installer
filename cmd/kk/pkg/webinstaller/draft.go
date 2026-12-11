package webinstaller

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const maskedValue = "[REDACTED]"

type Draft struct {
	YAML               string           `json:"yaml"`
	Artifact           string           `json:"artifact"`
	StorageMode        string           `json:"storageMode"`
	InitializeRegistry bool             `json:"initializeRegistry"`
	Ports              map[string][]int `json:"ports,omitempty"`
}

func draftHash(d Draft) string {
	b, _ := json.Marshal(d)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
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
				var v *yaml.Node
				if prev != nil && prev.Kind == yaml.MappingNode {
					for j := 0; j+1 < len(prev.Content); j += 2 {
						if prev.Content[j].Value == n.Content[i].Value {
							v = prev.Content[j+1]
							break
						}
					}
				}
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
func nodeName(n *yaml.Node) string {
	if n.Kind != yaml.MappingNode {
		return ""
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == "name" {
			return n.Content[i+1].Value
		}
	}
	return ""
}
func readDraft(dir string) (Draft, error) {
	var d Draft
	raw, err := os.ReadFile(filepath.Join(dir, ".kk-web", "draft.json"))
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
	return atomicPrivateFile(filepath.Join(dir, ".kk-web", "draft.json"), b)
}
