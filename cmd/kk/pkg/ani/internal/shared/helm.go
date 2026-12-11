/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package shared

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/localexec"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

var NewLocalRunner = localexec.New

func ShellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

// Pass the site's Registry settings; image names and versions stay in the Chart.
func HelmRegistryOptions(conf *common.KubeConf, key string) (string, error) {
	registry := conf.Cluster.Registry
	if err := ValidateRegistry(registry.PrivateRegistry); err != nil {
		return "", err
	}
	options := HelmStringOption(key, registry.PrivateRegistry)
	if registry.NamespaceRewrite != nil {
		value, err := json.Marshal(registry.NamespaceRewrite)
		if err != nil {
			return "", err
		}
		options += " --set-json " + ShellQuote("global.namespaceRewrite="+string(value))
	}
	return options, nil
}

// Pass only site and runtime changes; the Chart owns its defaults.
func HelmOverrideArgs(values map[string]interface{}) ([]string, error) {
	var args []string
	var visit func(string, interface{}) error
	visit = func(path string, value interface{}) error {
		after, err := json.Marshal(value)
		if err != nil {
			return err
		}
		if fields, ok := value.(map[string]interface{}); ok {
			keys := make([]string, 0, len(fields))
			for key := range fields {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				name := strings.NewReplacer("\\", "\\\\", ".", "\\.", "[", "\\[", "]", "\\]").Replace(key)
				if path != "" {
					name = path + "." + name
				}
				if err := visit(name, fields[key]); err != nil {
					return err
				}
			}
			return nil
		}
		if text, ok := value.(string); ok {
			text = strings.NewReplacer("\\", "\\\\", ",", "\\,", "{", "\\{", "}", "\\}").Replace(text)
			args = append(args, "--set-string", path+"="+text)
		} else {
			args = append(args, "--set-json", path+"="+string(after))
		}
		return nil
	}
	if err := visit("", values); err != nil {
		return nil, err
	}
	return args, nil
}

func HelmOverrideOptions(values map[string]interface{}) (string, error) {
	args, err := HelmOverrideArgs(values)
	if err != nil {
		return "", err
	}
	var options strings.Builder
	for i := 0; i < len(args); i += 2 {
		options.WriteString(" " + args[i] + " " + ShellQuote(args[i+1]))
	}
	return options.String(), nil
}

func KubernetesClient(rt connector.Runtime) (kubernetes.Interface, error) {
	c, err := clientcmd.BuildConfigFromFlags("", filepath.Join(rt.GetWorkDir(), fmt.Sprintf("config-%s", rt.GetObjName())))
	if err != nil {
		return nil, err
	}
	c.Timeout = 15 * time.Second
	return kubernetes.NewForConfig(c)
}

func HelmStringOption(name, value string) string {
	value = strings.NewReplacer("\\", "\\\\", ",", "\\,").Replace(value)
	return " --set-string '" + strings.ReplaceAll(name+"="+value, "'", "'\"'\"'") + "'"
}
