/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package postgresql

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/localexec"
	corev1 "k8s.io/api/core/v1"
)

type InstallPg struct{ common.KubeAction }

func (a *InstallPg) Execute(runtime connector.Runtime) error {
	cnpgChart := anishared.ShellQuote(anishared.MaterialPath(runtime, "ani/charts/cloudnative-pg"))
	pgChart := anishared.ShellQuote(anishared.MaterialPath(runtime, "ani/charts/ani-postgresql"))
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	runner := anishared.NewLocalRunner(runtime)
	cmd := "helm upgrade --install cloudnative-pg " + cnpgChart + " --namespace cnpg-system --create-namespace" + options + " --wait --timeout 10m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install CloudNativePG operator: %w", err)
	}
	if _, err := runner.Cmd("kubectl wait --for=condition=Established --timeout=180s crd/clusters.postgresql.cnpg.io", true); err != nil {
		return fmt.Errorf("wait for CloudNativePG Cluster CRD: %w", err)
	}
	if _, err := runner.Cmd("kubectl -n cnpg-system rollout status deployment/cloudnative-pg --timeout=300s", true); err != nil {
		return fmt.Errorf("wait for CloudNativePG operator: %w", err)
	}
	for _, webhook := range []string{
		"validatingwebhookconfiguration/cnpg-validating-webhook-configuration",
		"mutatingwebhookconfiguration/cnpg-mutating-webhook-configuration",
	} {
		if err := waitNonEmpty(runner, "kubectl get "+webhook+" -o jsonpath='{.webhooks[0].clientConfig.caBundle}'", 2*time.Minute); err != nil {
			return fmt.Errorf("wait for CloudNativePG webhook %s caBundle: %w", webhook, err)
		}
	}

	instances := postgresInstances(runner)
	if existing := existingPostgresInstances(runner); existing > instances {
		instances = existing
	}
	cmd = fmt.Sprintf("helm upgrade --install ani-postgresql %s --namespace ani-platform --create-namespace%s --set instances=%d --wait --wait-for-jobs --timeout 15m", pgChart, options, instances)
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install ANI PostgreSQL: %w", err)
	}
	if _, err := runner.Cmd("kubectl -n ani-platform wait cluster/postgresql --for=condition=Ready --timeout=15m", true); err != nil {
		return fmt.Errorf("wait for PostgreSQL cluster: %w", err)
	}
	if err := waitNonEmpty(runner, "kubectl -n ani-platform get endpoints postgresql -o jsonpath='{.subsets[*].addresses[*].ip}'", 3*time.Minute); err != nil {
		return fmt.Errorf("wait for PostgreSQL primary endpoint: %w", err)
	}
	return nil
}

func existingPostgresInstances(runner localexec.Runner) int {
	out, err := runner.Cmd("kubectl -n ani-platform get cluster postgresql -o jsonpath='{.spec.instances}' --ignore-not-found", false)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil || n < 1 {
		return 0
	}
	return n
}

func waitNonEmpty(runner localexec.Runner, cmd string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		out, err := runner.Cmd(cmd, false)
		if err == nil && strings.TrimSpace(out) != "" {
			return nil
		}
		if time.Now().After(deadline) {
			if err != nil {
				return err
			}
			return fmt.Errorf("timed out after %s waiting for non-empty output", timeout)
		}
		time.Sleep(2 * time.Second)
	}
}

func postgresInstances(runner localexec.Runner) int {
	out, err := runner.Cmd("kubectl get nodes -o json", false)
	var nodes corev1.NodeList
	if err != nil || json.Unmarshal([]byte(out), &nodes) != nil {
		return 1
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
				return 3
			}
		}
	}
	return 1
}
