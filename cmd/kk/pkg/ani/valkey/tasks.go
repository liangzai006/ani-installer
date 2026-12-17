/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package valkey

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/localexec"
	corev1 "k8s.io/api/core/v1"
)

type InstallValkey struct{ common.KubeAction }

func (a *InstallValkey) Execute(runtime connector.Runtime) error {
	chart := anishared.ShellQuote(anishared.MaterialPath(runtime, "ani/charts/ani-valkey"))
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}

	runner := anishared.NewLocalRunner(runtime)
	haEnabled := valkeyHAEnabled(runner)
	cmd := fmt.Sprintf("helm upgrade --install ani-valkey %s --namespace ani-platform --create-namespace%s --set ha.enabled=%t --wait --wait-for-jobs --timeout 15m", chart, options, haEnabled)
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install ANI Valkey: %w", err)
	}
	return nil
}

func valkeyHAEnabled(runner localexec.Runner) bool {
	if out, err := runner.Cmd("kubectl -n ani-platform get statefulset valkey -o jsonpath='{.spec.serviceName}' --ignore-not-found", false); err == nil {
		switch strings.TrimSpace(out) {
		case "valkey-headless":
			return true
		case "valkey":
			return false
		}
	}
	out, err := runner.Cmd("kubectl get nodes -o json", false)
	var nodes corev1.NodeList
	if err != nil || json.Unmarshal([]byte(out), &nodes) != nil {
		return false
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
				return true
			}
		}
	}
	return false
}
