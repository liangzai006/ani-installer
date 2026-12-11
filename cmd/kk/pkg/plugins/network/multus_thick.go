/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package network

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
	"text/template"

	sprig "github.com/Masterminds/sprig/v3"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
)

//go:embed multus/*.yaml
var multusFiles embed.FS

const multusPrimary = "01-kc-networking.conflist"
const multusShim = "00-multus.conf"
const nadPresentKey = "kcn-multus-nad-present"

type cniConfig struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Plugins []struct {
		Type string `json:"type"`
	} `json:"plugins"`
	ClusterNetwork     string            `json:"clusterNetwork"`
	Delegates          []json.RawMessage `json:"delegates"`
	NamespaceIsolation bool              `json:"namespaceIsolation"`
}

func validateCNIFileNames(files []string, allowMultus bool) error {
	for _, file := range files {
		if !(strings.HasSuffix(file, ".conf") || strings.HasSuffix(file, ".conflist") || strings.HasSuffix(file, ".json")) {
			continue
		}
		if file != multusPrimary && !(allowMultus && file == multusShim) {
			return fmt.Errorf("unexpected CNI configuration %q", file)
		}
	}
	return nil
}

func validateMultusCNI(files []string, primary, shim []byte) error {
	if err := validateCNIFileNames(files, true); err != nil {
		return err
	}
	var c cniConfig
	if err := json.Unmarshal(primary, &c); err != nil {
		return fmt.Errorf("parse KCN primary CNI: %w", err)
	}
	if len(c.Plugins) == 0 || c.Plugins[0].Type != "kc-networking" {
		return fmt.Errorf("KCN primary CNI has an unexpected first plugin")
	}
	for _, plugin := range c.Plugins {
		if plugin.Type == "multus" || plugin.Type == "multus-shim" {
			return fmt.Errorf("KCN primary CNI recursively delegates to Multus")
		}
	}
	if len(shim) == 0 {
		return nil
	}
	var m cniConfig
	if err := json.Unmarshal(shim, &m); err != nil {
		return fmt.Errorf("parse existing Multus CNI: %w", err)
	}
	if m.Type != "multus-shim" || m.Name != "multus-cni-network" || m.ClusterNetwork != "/host/etc/cni/net.d/"+multusPrimary || len(m.Delegates) != 0 || !m.NamespaceIsolation {
		return fmt.Errorf("existing Multus CNI does not match the KCN thick configuration")
	}
	return nil
}

func validateNADCRD(raw []byte) error {
	var crd apiextensionsv1.CustomResourceDefinition
	if err := json.Unmarshal(raw, &crd); err != nil {
		return fmt.Errorf("parse existing NAD CRD: %w", err)
	}
	if crd.Spec.Group != "k8s.cni.cncf.io" || crd.Spec.Scope != apiextensionsv1.NamespaceScoped || crd.Spec.Names.Kind != "NetworkAttachmentDefinition" {
		return fmt.Errorf("existing NAD CRD has incompatible identity")
	}
	for _, v := range crd.Spec.Versions {
		if v.Name != "v1" || !v.Served || !v.Storage || v.Schema == nil || v.Schema.OpenAPIV3Schema == nil {
			continue
		}
		spec, ok := v.Schema.OpenAPIV3Schema.Properties["spec"]
		if !ok {
			break
		}
		config, ok := spec.Properties["config"]
		if ok && config.Type == "string" {
			return nil
		}
	}
	return fmt.Errorf("existing NAD CRD has incompatible v1 schema")
}

func multusTemplate(name, file string) *template.Template {
	data, err := multusFiles.ReadFile(file)
	if err != nil {
		panic(err)
	}
	return template.Must(template.New(name).Funcs(sprig.TxtFuncMap()).Parse(string(data)))
}



type checkMultusPrimary struct {
	common.KubeAction
	requireShim bool
}

func (a *checkMultusPrimary) Execute(runtime connector.Runtime) error {
	r := runtime.GetRunner()
	if _, err := r.SudoCmd("test -S /run/containerd/containerd.sock && test -d /etc/cni/net.d && test -d /opt/cni/bin && test -x /opt/cni/bin/bridge && test -x /opt/cni/bin/host-local && test -x /opt/cni/bin/loopback && test -x /opt/cni/bin/portmap && test -x /opt/cni/bin/kc-networking", true); err != nil {
		return fmt.Errorf("Multus node dependencies: %w", err)
	}
	paths, err := r.SudoCmd("crictl --runtime-endpoint unix:///run/containerd/containerd.sock info", false)
	if err != nil || !validContainerdCNIPaths(paths) {
		return fmt.Errorf("Multus requires containerd CNI paths /opt/cni/bin and /etc/cni/net.d")
	}
	listing, err := r.SudoCmd("ls -1 /etc/cni/net.d", false)
	if err != nil {
		return err
	}
	files := strings.Fields(listing)
	primary, err := r.SudoCmd("cat /etc/cni/net.d/"+multusPrimary, false)
	if err != nil {
		return err
	}
	shim := ""
	for _, name := range files {
		if name == multusShim {
			shim, err = r.SudoCmd("cat /etc/cni/net.d/"+multusShim, false)
			if err != nil {
				return err
			}
			if strings.TrimSpace(shim) == "" {
				return fmt.Errorf("existing Multus CNI configuration is empty")
			}
		}
	}
	if a.requireShim {
		if shim == "" {
			return fmt.Errorf("Multus shim configuration is missing")
		}
		if _, err := r.SudoCmd("test -S /run/multus/multus.sock && test -x /opt/cni/bin/multus-shim", true); err != nil {
			return err
		}
	}
	if err := validateMultusCNI(files, []byte(primary), []byte(shim)); err != nil {
		return fmt.Errorf("node %s: %w", runtime.RemoteHost().GetName(), err)
	}
	return nil
}

func validContainerdCNIPaths(output string) bool {
	var info interface{}
	if json.Unmarshal([]byte(output), &info) != nil {
		return false
	}
	binFound, confFound := false, false
	var walk func(interface{})
	walk = func(value interface{}) {
		switch v := value.(type) {
		case map[string]interface{}:
			for key, item := range v {
				switch strings.ToLower(key) {
				case "bindir", "bindirs":
					binFound = binFound || containsCNIPath(item, "/opt/cni/bin")
				case "confdir", "cniconfigdir":
					confFound = confFound || containsCNIPath(item, "/etc/cni/net.d")
				}
				walk(item)
			}
		case []interface{}:
			for _, item := range v {
				walk(item)
			}
		}
	}
	walk(info)
	return binFound && confFound
}

func containsCNIPath(value interface{}, want string) bool {
	switch v := value.(type) {
	case string:
		return v == want
	case []interface{}:
		for _, item := range v {
			if containsCNIPath(item, want) {
				return true
			}
		}
	}
	return false
}

type checkMultusOwnership struct{ common.KubeAction }

func (a *checkMultusOwnership) Execute(runtime connector.Runtime) error {
	r := runtime.GetRunner()
	crd, err := r.SudoCmd("/usr/local/bin/kubectl get crd network-attachment-definitions.k8s.cni.cncf.io --ignore-not-found -o json", false)
	if err != nil {
		return err
	}
	present := strings.TrimSpace(crd) != ""
	if present {
		if err := validateNADCRD([]byte(crd)); err != nil {
			return err
		}
	}
	resources := []string{"clusterrole ani-multus", "clusterrolebinding ani-multus", "serviceaccount ani-multus -n kube-system", "configmap ani-multus-daemon-config -n kube-system", "daemonset ani-multus -n kube-system"}
	for _, resource := range resources {
		out, err := r.SudoCmd("/usr/local/bin/kubectl get "+resource+" --ignore-not-found -o json", false)
		if err != nil {
			return err
		}
		if strings.TrimSpace(out) == "" {
			continue
		}
		var object struct {
			Metadata struct {
				Labels map[string]string `json:"labels"`
			} `json:"metadata"`
		}
		if err := json.Unmarshal([]byte(out), &object); err != nil {
			return err
		}
		if object.Metadata.Labels["ani.io/managed-by"] != a.KubeConf.ClusterName {
			return fmt.Errorf("existing %s is not owned by this ANI cluster", resource)
		}
	}
	a.PipelineCache.Set(nadPresentKey, present)
	return nil
}

type prepareMultusDirs struct{ common.KubeAction }

func (a *prepareMultusDirs) Execute(runtime connector.Runtime) error {
	_, err := runtime.GetRunner().SudoCmd("install -d -m 0755 /etc/cni/multus/net.d /var/lib/cni/multus /run/k8s.cni.cncf.io /run/netns /run/multus", true)
	return err
}

type deployMultusThick struct{ common.KubeAction }

func (a *deployMultusThick) Execute(runtime connector.Runtime) error {
	present, ok := a.PipelineCache.GetMustBool(nadPresentKey)
	if !ok {
		return fmt.Errorf("Multus NAD preflight state missing")
	}
	cmds := []string{}
	if !present {
		cmds = append(cmds, "/usr/local/bin/kubectl apply --server-side -f /etc/kubernetes/multus-nad.yaml")
	}
	cmds = append(cmds, "/usr/local/bin/kubectl wait --for=condition=Established --timeout=180s crd/network-attachment-definitions.k8s.cni.cncf.io", "/usr/local/bin/kubectl apply --server-side -f /etc/kubernetes/multus-thick.yaml", "/usr/local/bin/kubectl -n kube-system rollout status daemonset/ani-multus --timeout=600s")
	for _, cmd := range cmds {
		if _, err := runtime.GetRunner().SudoCmd(cmd, true); err != nil {
			return fmt.Errorf("Multus installation: %w", err)
		}
	}
	return nil
}
