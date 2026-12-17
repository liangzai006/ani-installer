/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package observability

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallObservability struct {
	common.KubeAction
	Reconcile bool
}

const nodeUIDLabel = "ani.io/node-uid"

type clusterNodeList struct {
	Items []struct {
		Metadata struct {
			Name   string            `json:"name"`
			UID    string            `json:"uid"`
			Labels map[string]string `json:"labels"`
		} `json:"metadata"`
	} `json:"items"`
}

type cmdRunner interface {
	Cmd(string, bool) (string, error)
}

func syncNodeUIDLabels(runner cmdRunner) ([]string, error) {
	out, err := runner.Cmd("kubectl get nodes -o json", false)
	if err != nil {
		return nil, fmt.Errorf("list cluster nodes: %w", err)
	}
	var list clusterNodeList
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return nil, fmt.Errorf("parse cluster nodes: %w", err)
	}
	nodes := make([]string, 0, len(list.Items))
	for _, item := range list.Items {
		name := strings.TrimSpace(item.Metadata.Name)
		uid := strings.TrimSpace(item.Metadata.UID)
		if name == "" || uid == "" {
			continue
		}
		nodes = append(nodes, name)
		if item.Metadata.Labels[nodeUIDLabel] != uid {
			cmd := fmt.Sprintf("kubectl label node %s %s=%s --overwrite", name, nodeUIDLabel, uid)
			if _, err := runner.Cmd(cmd, true); err != nil {
				return nil, fmt.Errorf("label node %s with %s: %w", name, nodeUIDLabel, err)
			}
		}
	}
	return nodes, nil
}

func needsObservabilityUpgrade(runner cmdRunner, wantDenglin bool) (bool, error) {
	valOut, err := runner.Cmd("helm get values ani-observability --namespace ani-system -o json", false)
	if err != nil {
		return true, nil
	}
	var deployed struct {
		HasDenglinNodes bool `json:"hasDenglinNodes"`
	}
	if err := json.Unmarshal([]byte(valOut), &deployed); err != nil {
		return true, nil
	}
	if deployed.HasDenglinNodes != wantDenglin {
		return true, nil
	}
	attached, err := runner.Cmd("kubectl -n ani-observability get servicemonitor ani-gpu-nvml-v11 --ignore-not-found -o jsonpath='{.spec.attachMetadata.node}'", false)
	if err != nil {
		return true, nil
	}
	return strings.TrimSpace(attached) != "true", nil
}

func (a *InstallObservability) Execute(rt connector.Runtime) (result error) {
	runner := anishared.NewLocalRunner(rt)
	if a.Reconcile {
		out, err := runner.Cmd("helm list --namespace ani-system --filter '^ani-observability$' -o json", false)
		if err != nil {
			return fmt.Errorf("check observability release: %w", err)
		}
		var releases []struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal([]byte(out), &releases); err != nil {
			return fmt.Errorf("parse observability release list: %w", err)
		}
		if len(releases) == 0 {
			return nil
		}
	}

	nodes, err := syncNodeUIDLabels(runner)
	if err != nil {
		return err
	}
	// A deleted node may still be listed in the Cluster config.
	hasDenglin := false
	for _, host := range a.KubeConf.Cluster.Hosts {
		if strings.EqualFold(host.GPU, common.Denglin) && slices.Contains(nodes, host.Name) {
			hasDenglin = true
			break
		}
	}
	if a.Reconcile {
		upgradeNeeded, err := needsObservabilityUpgrade(runner, hasDenglin)
		if err != nil {
			return err
		}
		if !upgradeNeeded {
			return nil
		}
	}

	chart := anishared.MaterialPath(rt, "ani/charts/ani-observability")
	var options string
	values := map[string]interface{}{
		"hasDenglinNodes": hasDenglin,
	}
	if a.Reconcile {
		options = " --reset-then-reuse-values --no-hooks"
	} else {
		var err error
		options, err = anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
		if err != nil {
			return err
		}
		if err := anishared.AdoptANIConfigMap(rt, "ani-system", "ani-observability-logs-profile", "ani-observability"); err != nil {
			return err
		}
	}

	clusterID := ""
	if identity := anishared.CachedClusterIdentity(a.PipelineCache); identity != nil {
		clusterID = strings.TrimSpace(identity.ClusterID)
	}
	if clusterID == "" {
		out, err := runner.Cmd("kubectl get ns kube-system -o jsonpath='{.metadata.uid}'", false)
		if err != nil {
			return fmt.Errorf("read kube-system uid: %w", err)
		}
		clusterID = strings.TrimSpace(out)
	}
	if clusterID != "" {
		values["clusterID"] = clusterID
	}

	overrides, err := anishared.HelmOverrideOptions(values)
	if err != nil {
		return err
	}
	options += overrides
	cmd := "helm upgrade --install ani-observability " + chart + " --namespace ani-system --create-namespace" + options + " --wait --wait-for-jobs --timeout 20m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install observability: %w", err)
	}
	if _, err := runner.Cmd("kubectl wait --for=condition=Ready --timeout=300s -n ani-system certificate/ani-observability-server", true); err != nil {
		return fmt.Errorf("wait for observability: %w", err)
	}
	return nil
}
