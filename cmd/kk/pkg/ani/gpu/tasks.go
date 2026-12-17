/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package gpu

import (
	"encoding/json"
	"fmt"
	"reflect"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallGPUPlugin struct {
	common.KubeAction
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

func (a *InstallGPUPlugin) Execute(rt connector.Runtime) error {
	hosts := anishared.NvidiaNodeNames(a.KubeConf.Cluster)
	if len(hosts) == 0 && !a.RemoveNode {
		return nil
	}
	runner := anishared.NewLocalRunner(rt)
	var current struct {
		NodeConfig struct {
			Configs []map[string]interface{} `json:"configs"`
		} `json:"nodeConfig"`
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
	if len(releases) > 0 {
		deployed = releases[0].Status == "deployed"
		out, err = runner.Cmd("helm get values volcano-vgpu-device-plugin --namespace kube-system -o json", false)
		if err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(out), &current); err != nil {
			return err
		}
	}
	remove := ""
	if a.RemoveNode {
		// Delete only the selected node, including when the Config no longer
		// contains its gpu field. Never install a missing release on deletion.
		hosts = nil
		remove = a.KubeConf.Arg.NodeName
	}
	nodes := ReconcileGPUNodeConfigs(current.NodeConfig.Configs, hosts, remove)
	if a.RemoveNode && len(nodes) == len(current.NodeConfig.Configs) {
		return nil
	}
	if deployed && reflect.DeepEqual(current.NodeConfig.Configs, nodes) {
		return nil
	}
	jsonConfig, err := json.Marshal(nodes)
	if err != nil {
		return err
	}
	chart := anishared.MaterialPath(rt, "ani/charts/volcano-vgpu-device-plugin")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	command := "helm upgrade --install volcano-vgpu-device-plugin " + chart + " --namespace kube-system" + options +
		" --set-json " + anishared.ShellQuote("nodeConfig.configs="+string(jsonConfig)) + " --wait --timeout 10m"
	if _, err := runner.Cmd(command, true); err != nil {
		return fmt.Errorf("update Volcano GPU device plugin: %w", err)
	}
	return nil
}
