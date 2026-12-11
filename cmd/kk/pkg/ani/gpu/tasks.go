/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package gpu

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	corev1 "k8s.io/api/core/v1"
)

type InstallGPUPlugin struct {
	common.KubeAction
	Reconcile  bool
	RemoveNode bool
}

// Keep the installed per-node settings; only new NVIDIA nodes receive defaults.
func ReconcileGPUNodeConfigs(current []map[string]interface{}, hosts []string, remove string) []map[string]interface{} {
	nodes := make([]map[string]interface{}, 0, len(current)+len(hosts))
	known := make(map[string]bool)
	for _, node := range current {
		name, _ := node["name"].(string)
		if name != remove {
			nodes = append(nodes, node)
			known[name] = true
		}
	}
	for _, name := range hosts {
		if name != remove && !known[name] {
			nodes = append(nodes, map[string]interface{}{"name": name, "operatingmode": "hami-core", "devicesplitcount": 1, "devicememoryscaling": 1, "migstrategy": "none"})
			known[name] = true
		}
	}
	return nodes
}

func GpuNodeAffinity(affinity map[string]interface{}, nodes []map[string]interface{}) map[string]interface{} {
	if affinity == nil {
		affinity = make(map[string]interface{})
	}
	nodeAffinity, _ := affinity["nodeAffinity"].(map[string]interface{})
	if nodeAffinity == nil {
		nodeAffinity = make(map[string]interface{})
		affinity["nodeAffinity"] = nodeAffinity
	}
	// An empty term matches no nodes, keeping the DaemonSet off CPU nodes
	// after the last GPU node is removed.
	terms := []corev1.NodeSelectorTerm{{}}
	if len(nodes) > 0 {
		names := make([]string, 0, len(nodes))
		for _, node := range nodes {
			names = append(names, node["name"].(string))
		}
		terms[0].MatchFields = []corev1.NodeSelectorRequirement{{Key: "metadata.name", Operator: corev1.NodeSelectorOpIn, Values: names}}
	}
	nodeAffinity["requiredDuringSchedulingIgnoredDuringExecution"] = corev1.NodeSelector{NodeSelectorTerms: terms}
	return affinity
}

func (a *InstallGPUPlugin) Execute(rt connector.Runtime) (result error) {
	hosts := anishared.NvidiaNodeNames(a.KubeConf.Cluster)
	if len(hosts) == 0 && !a.RemoveNode {
		return nil
	}
	runner := anishared.NewLocalRunner(rt)
	var current struct {
		NodeConfig struct {
			Configs []map[string]interface{} `json:"configs"`
		} `json:"nodeConfig"`
		Affinity map[string]interface{} `json:"affinity"`
	}
	deployed := false
	out, err := runner.Cmd("helm list --namespace kube-system --filter '^volcano-vgpu-device-plugin$' -o json", false)
	if err != nil {
		return err
	}
	var releases []struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal([]byte(out), &releases); err != nil {
		return err
	}
	installed := len(releases) > 0
	if installed {
		deployed = releases[0].Status == "deployed"
		out, err = runner.Cmd("helm get values volcano-vgpu-device-plugin --namespace kube-system -o json", false)
		if err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(out), &current); err != nil {
			return err
		}
	}
	if a.RemoveNode {
		// Delete only the selected node, including when the Config no longer
		// contains its gpu field. Never install a missing release on deletion.
		hosts = nil
		found := false
		for _, node := range current.NodeConfig.Configs {
			found = found || node["name"] == a.KubeConf.Arg.NodeName
		}
		if !found {
			return nil
		}
	}
	remove := ""
	if a.RemoveNode {
		remove = a.KubeConf.Arg.NodeName
	}
	nodes := ReconcileGPUNodeConfigs(current.NodeConfig.Configs, hosts, remove)
	if a.Reconcile && deployed && reflect.DeepEqual(current.NodeConfig.Configs, nodes) {
		return nil
	}
	jsonConfig, err := json.Marshal(nodes)
	if err != nil {
		return err
	}
	affinity, err := json.Marshal(GpuNodeAffinity(current.Affinity, nodes))
	if err != nil {
		return err
	}
	chartPath := anishared.MaterialPath(rt, "ani/charts/volcano-vgpu-device-plugin")
	quote := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }
	options := ""
	if installed && a.Reconcile {
		options = " --reuse-values"
	} else {
		options, err = anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
		if err != nil {
			return err
		}
	}
	chart := chartPath
	operation := "upgrade --install"
	if installed {
		operation = "upgrade"
	}
	command := "helm " + operation + " volcano-vgpu-device-plugin " + chart + " --namespace kube-system" + options +
		" --set-json " + quote("nodeConfig.configs="+string(jsonConfig)) +
		" --set-json " + quote("affinity="+string(affinity)) + " --wait --timeout 10m"
	if _, err := runner.Cmd(command, true); err != nil {
		return fmt.Errorf("update Volcano GPU device plugin: %w", err)
	}
	return nil
}
