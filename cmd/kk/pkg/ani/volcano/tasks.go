/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package volcano

import (
	"fmt"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"sigs.k8s.io/yaml"
)

type InstallVolcano struct {
	common.KubeAction
	ReconcileGPU bool
}

func (a *InstallVolcano) Execute(rt connector.Runtime) (result error) {
	if a.ReconcileGPU && len(anishared.NvidiaNodeNames(a.KubeConf.Cluster)) == 0 {
		return nil
	}
	host := a.KubeConf.Cluster.Registry.PrivateRegistry
	if err := anishared.ValidateRegistry(host); err != nil {
		return err
	}
	chart := anishared.MaterialPath(rt, "ani/charts/volcano")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	values := map[string]interface{}{}
	var all map[string]interface{}
	if a.ReconcileGPU {
		current, err := anishared.NewLocalRunner(rt).Cmd("helm get values ani-volcano --namespace volcano-system --all -o json", false)
		if err != nil {
			return err
		}
		if err := yaml.Unmarshal([]byte(current), &all); err != nil {
			return err
		}
	}
	if len(anishared.NvidiaNodeNames(a.KubeConf.Cluster)) > 0 {
		anishared.SetClusterValue(values, true, "custom", "vgpuEnabled")
	}
	custom, _ := all["custom"].(map[string]interface{})
	configText, _ := custom["scheduler_config_override"].(string)
	if a.ReconcileGPU && configText != "" {
		var scheduler map[string]interface{}
		if err := yaml.Unmarshal([]byte(configText), &scheduler); err != nil {
			return err
		}
		tiers, _ := scheduler["tiers"].([]interface{})
		if len(tiers) == 0 {
			tiers = []interface{}{map[string]interface{}{"plugins": []interface{}{}}}
		}
		found := false
		changed := false
		for _, value := range tiers {
			tier, ok := value.(map[string]interface{})
			if !ok {
				return fmt.Errorf("invalid Volcano scheduler tier")
			}
			plugins, _ := tier["plugins"].([]interface{})
			for _, value := range plugins {
				plugin, ok := value.(map[string]interface{})
				if !ok {
					return fmt.Errorf("invalid Volcano scheduler plugin")
				}
				if plugin["name"] == "deviceshare" {
					arguments, _ := plugin["arguments"].(map[string]interface{})
					if arguments == nil {
						arguments = map[string]interface{}{}
						plugin["arguments"] = arguments
					}
					if arguments["deviceshare.VGPUEnable"] != true {
						arguments["deviceshare.VGPUEnable"] = true
						changed = true
					}
					found = true
				}
			}
		}
		if !found {
			changed = true
			last := tiers[len(tiers)-1].(map[string]interface{})
			plugins, _ := last["plugins"].([]interface{})
			last["plugins"] = append(plugins, map[string]interface{}{"name": "deviceshare", "arguments": map[string]interface{}{"deviceshare.VGPUEnable": true}})
		}
		if a.ReconcileGPU && !changed {
			return nil
		}
		scheduler["tiers"] = tiers
		updated, err := yaml.Marshal(scheduler)
		if err != nil {
			return err
		}
		anishared.SetClusterValue(values, string(updated), "custom", "scheduler_config_override")
	}
	overrides, err := anishared.HelmOverrideOptions(values)
	if err != nil {
		return err
	}
	options += overrides
	runner := anishared.NewLocalRunner(rt)
	command := "helm upgrade --install ani-volcano " + chart + " --namespace volcano-system --create-namespace"
	if a.ReconcileGPU {
		command = "helm upgrade ani-volcano " + chart + " --namespace volcano-system --reuse-values"
	}
	commands := []string{command + options + " --wait --wait-for-jobs --timeout 15m"}
	if !a.ReconcileGPU {
		commands = append(commands, "kubectl wait --for=condition=Established --timeout=300s crd/queues.scheduling.volcano.sh crd/podgroups.scheduling.volcano.sh crd/jobflows.flow.volcano.sh crd/jobtemplates.flow.volcano.sh")
	}
	for _, cmd := range commands {
		if _, err := runner.Cmd(cmd, true); err != nil {
			return fmt.Errorf("install Volcano: %w", err)
		}
	}
	return nil
}
