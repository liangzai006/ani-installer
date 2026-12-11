/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package kb

import (
	"fmt"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type PrepareKBStorage struct{ common.KubeAction }

func (a *PrepareKBStorage) Execute(rt connector.Runtime) error {
	chart := anishared.MaterialPath(rt, "ani/charts/ani-s3-bootstrap")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	options += anishared.HelmStringOption("profile", "kb")
	options += anishared.HelmStringOption("consoleURL", a.KubeConf.Cluster.ANI.Public.ConsoleURL)
	_, err = anishared.NewLocalRunner(rt).Cmd("helm upgrade --install ani-kb-storage "+chart+" --namespace ani-system --create-namespace"+options+" --wait --wait-for-jobs --timeout 15m", true)
	return err
}

type InstallKB struct{ common.KubeAction }

func (a *InstallKB) Execute(rt connector.Runtime) error {
	chart := anishared.MaterialPath(rt, "ani/charts/ani-kb")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	if config := a.KubeConf.Cluster.ANI.KB.UploadClose; config != nil {
		overrides, err := anishared.HelmOverrideOptions(map[string]interface{}{
			"uploadClose": map[string]interface{}{
				"legacyMaxTTLSeconds":        config.LegacyMaxTTLSeconds,
				"maxRequestDurationSeconds":  config.MaxRequestDurationSeconds,
				"maxRequestDurationVerified": config.MaxRequestDurationVerified,
			},
		})
		if err != nil {
			return err
		}
		options += overrides
	}
	_, err = anishared.NewLocalRunner(rt).Cmd("helm upgrade --install ani-kb "+chart+" --namespace ani-system --create-namespace"+options+" --wait --wait-for-jobs --timeout 20m", true)
	if err != nil {
		return fmt.Errorf("install ANI knowledge base: %w", err)
	}
	return nil
}
