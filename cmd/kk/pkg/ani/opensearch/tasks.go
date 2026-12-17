/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package opensearch

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/localexec"
	corev1 "k8s.io/api/core/v1"
)

type InstallOpenSearch struct{ common.KubeAction }

func (a *InstallOpenSearch) Execute(rt connector.Runtime) error {
	chart := anishared.ShellQuote(anishared.MaterialPath(rt, "ani/charts/opensearch"))
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.dockerRegistry")
	if err != nil {
		return err
	}
	runner := anishared.NewLocalRunner(rt)
	replicas, err := openSearchReplicas(runner)
	if err != nil {
		return err
	}
	if replicas >= 3 {
		options += fmt.Sprintf(" --set singleNode=false --set replicas=%d", replicas)
	} else {
		options += " --set singleNode=true"
	}
	_, err = runner.Cmd("helm upgrade --install ani-opensearch-master "+chart+" --namespace ani-observability"+options+" --wait --wait-for-jobs --timeout 30m", true)
	return err
}

func openSearchReplicas(runner localexec.Runner) (int, error) {
	// Keep the discovery mode of an existing data volume on reruns.
	out, err := runner.Cmd("kubectl -n ani-observability get statefulset ani-opensearch-master -o jsonpath='{.spec.replicas}' --ignore-not-found", false)
	if err != nil {
		return 0, fmt.Errorf("read OpenSearch StatefulSet: %w", err)
	}
	if current := strings.TrimSpace(out); current != "" {
		n, err := strconv.Atoi(current)
		if err != nil || (n != 1 && n < 3) {
			return 0, fmt.Errorf("unsupported OpenSearch StatefulSet replica count %q", current)
		}
		return n, nil
	}

	out, err = runner.Cmd("kubectl get nodes -o json", false)
	if err != nil {
		return 0, fmt.Errorf("list nodes for OpenSearch: %w", err)
	}
	var nodes corev1.NodeList
	if err := json.Unmarshal([]byte(out), &nodes); err != nil {
		return 0, err
	}
	ready := 0
	for i := range nodes.Items {
		node := &nodes.Items[i]
		if node.Spec.Unschedulable || slices.ContainsFunc(node.Spec.Taints, func(t corev1.Taint) bool {
			return (t.Key == "node-role.kubernetes.io/control-plane" || t.Key == "node-role.kubernetes.io/master") &&
				(t.Effect == corev1.TaintEffectNoSchedule || t.Effect == corev1.TaintEffectNoExecute)
		}) {
			continue
		}
		if slices.ContainsFunc(node.Status.Conditions, func(c corev1.NodeCondition) bool {
			return c.Type == corev1.NodeReady && c.Status == corev1.ConditionTrue
		}) {
			ready++
			if ready == 3 {
				return 3, nil
			}
		}
	}
	return 1, nil
}
