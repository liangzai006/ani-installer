/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package fluentbit

import (
	"fmt"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallFluentBit struct{ common.KubeAction }

func (a *InstallFluentBit) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/ani-fluent-bit")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	values := map[string]interface{}{"registry": a.KubeConf.Cluster.Registry.PrivateRegistry}
	if rewrite := a.KubeConf.Cluster.Registry.NamespaceRewrite; rewrite != nil {
		values["namespaceRewrite"] = rewrite
	}
	overrides, err := anishared.HelmOverrideOptions(map[string]interface{}{"fluent-bit": map[string]interface{}{"image": values, "hotReload": map[string]interface{}{"image": values}}})
	if err != nil {
		return err
	}
	options += overrides
	runner := anishared.NewLocalRunner(rt)
	cmd := "helm upgrade --install ani-fluent-bit " + chart + " --namespace ani-observability --create-namespace" + options + " --wait --wait-for-jobs --timeout 20m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install fluent-bit: %w", err)
	}
	return nil
}
