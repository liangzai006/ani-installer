/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package observability

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallObservability struct {
	common.KubeAction
	Reconcile bool
}

type AcceleratorNode struct {
	Name string `json:"name"`
	UID  string `json:"uid"`
}

func ParseAcceleratorNodes(raw string) []AcceleratorNode {
	seen := make(map[string]string)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		seen[fields[0]] = fields[1]
	}
	nodes := make([]AcceleratorNode, 0, len(seen))
	for name, uid := range seen {
		nodes = append(nodes, AcceleratorNode{Name: name, UID: uid})
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Name < nodes[j].Name })
	return nodes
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

	chart := anishared.MaterialPath(rt, "ani/charts/ani-observability")
	var options string
	values := map[string]interface{}{}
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

	nodesOut, err := runner.Cmd(`kubectl get nodes -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{.metadata.uid}{"\n"}{end}'`, false)
	if err != nil {
		return fmt.Errorf("list cluster node uids: %w", err)
	}
	nodes := ParseAcceleratorNodes(nodesOut)
	values["acceleratorNodes"] = nodes
	// A deleted node may still be listed in the Cluster config.
	values["hasDenglinNodes"] = false
	for _, host := range a.KubeConf.Cluster.Hosts {
		if strings.EqualFold(host.GPU, common.Denglin) && slices.ContainsFunc(nodes, func(n AcceleratorNode) bool { return n.Name == host.Name }) {
			values["hasDenglinNodes"] = true
			break
		}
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
