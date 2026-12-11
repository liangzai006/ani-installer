/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package certmanager

import (
	"fmt"
	"strings"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type InstallCertificates struct{ common.KubeAction }

// The chart and its values remain ordinary files on the KK execution host.
func (a *InstallCertificates) Execute(runtime connector.Runtime) (result error) {
	host := a.KubeConf.Cluster.Registry.PrivateRegistry
	if err := anishared.ValidateRegistry(host); err != nil {
		return err
	}
	controllerRepo, err := anishared.RepositoryForRegistry(host, "quay.io/jetstack/cert-manager-controller", a.KubeConf.Cluster.Registry.NamespaceRewrite)
	if err != nil {
		return err
	}
	imageNamespace := strings.TrimSuffix(strings.TrimPrefix(controllerRepo, host+"/"), "/cert-manager-controller")
	chart := anishared.MaterialPath(runtime, "ani/charts/cert-manager")
	runner := anishared.NewLocalRunner(runtime)
	commands := []string{
		"helm upgrade --install cert-manager " + chart + " --namespace cert-manager --create-namespace --set-string imageRegistry=" + host + " --set-string imageNamespace=" + imageNamespace + " --wait --timeout 10m",
		"kubectl wait --for=condition=Established --timeout=300s customresourcedefinition/certificates.cert-manager.io customresourcedefinition/issuers.cert-manager.io customresourcedefinition/clusterissuers.cert-manager.io",
		"helm upgrade --install cert-manager " + chart + " --namespace cert-manager --create-namespace --set-string imageRegistry=" + host + " --set-string imageNamespace=" + imageNamespace + " --wait --timeout 10m",
		"kubectl wait --for=condition=Ready --timeout=600s -n cert-manager certificate/ani-root-ca",
		"kubectl wait --for=condition=Ready --timeout=600s clusterissuer/ani-ca",
	}
	for _, cmd := range commands {
		if _, err := runner.Cmd(cmd, true); err != nil {
			return fmt.Errorf("install ANI certificate prerequisites: %w", err)
		}
	}
	return nil
}
