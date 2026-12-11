/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package higress

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/registryca"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

type ReadHigressRegistryCA struct{ common.KubeAction }

func (a *ReadHigressRegistryCA) Execute(rt connector.Runtime) error {
	if a.KubeConf.Arg.IgnoreErr {
		return fmt.Errorf("Higress registry trust cannot be prepared with --ignore-err")
	}
	ca, err := rt.GetRunner().SudoCmd("cat /etc/ssl/registry/ssl/ca.crt", false)
	if err != nil {
		return fmt.Errorf("read KK registry CA: %w", err)
	}
	system, err := rt.GetRunner().SudoCmd("cat /etc/ssl/certs/ca-certificates.crt", false)
	if err != nil {
		return fmt.Errorf("read system CA bundle: %w", err)
	}
	a.ModuleCache.Set("higress-registry-ca", ca)
	a.ModuleCache.Set("higress-system-ca", system)
	return nil
}

type PublishHigressRegistryCA struct{ common.KubeAction }

func (a *PublishHigressRegistryCA) Execute(rt connector.Runtime) error {
	ca, ok := a.ModuleCache.GetMustString("higress-registry-ca")
	if !ok {
		return fmt.Errorf("registry CA was not read")
	}
	system, ok := a.ModuleCache.GetMustString("higress-system-ca")
	if !ok {
		return fmt.Errorf("system CA bundle was not read")
	}
	bundle, err := registryca.Bundle(ca, system, time.Now())
	if err != nil {
		return err
	}
	config, err := clientcmd.BuildConfigFromFlags("", filepath.Join(rt.GetWorkDir(), fmt.Sprintf("config-%s", rt.GetObjName())))
	if err != nil {
		return err
	}
	config.Timeout = 15 * time.Second
	client, err := kubernetes.NewForConfig(config)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := client.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "higress-system"}}, metav1.CreateOptions{}); err != nil && !apierrors.IsAlreadyExists(err) {
		return err
	}
	// Keep the legacy ownership marker so an existing installation can be reused.
	return registryca.Publish(ctx, client, "higress-system", "ani-inference-registry-ca", "higress", bundle)
}

type InstallHigress struct{ common.KubeAction }

func (a *InstallHigress) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/higress")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.hub")
	if err != nil {
		return err
	}
	var pluginValues strings.Builder
	if enabled := a.KubeConf.Cluster.ANI.Inference.AIProxy.Enabled; enabled != nil {
		fmt.Fprintf(&pluginValues, " --set ani.aiProxy.enabled=%t", *enabled)
	}
	if gateway := a.KubeConf.Cluster.ANI.Inference.Gateway.PublicBaseURL; gateway != "" {
		u, err := url.Parse(gateway)
		if err != nil || u.Hostname() == "" {
			return fmt.Errorf("invalid ANI inference gateway publicBaseURL")
		}
		key := "publicDNS"
		if net.ParseIP(u.Hostname()) != nil {
			key = "publicIP"
		}
		value := strings.ReplaceAll("ani.certificate."+key+"="+u.Hostname(), "'", "'\\''")
		fmt.Fprintf(&pluginValues, " --set-string '%s'", value)
	}
	if console := a.KubeConf.Cluster.ANI.Public.ConsoleURL; console != "" {
		pluginValues.WriteString(anishared.HelmStringOption("ani.plugins.ani-inference-cors.defaultConfig.allow_origins[0]", console))
	}
	runner := anishared.NewLocalRunner(rt)
	cmd := "helm upgrade --install higress " + chart + " --namespace higress-system" + options + pluginValues.String() + " --wait --wait-for-jobs --timeout 15m"
	if _, err := runner.Cmd(cmd, true); err != nil {
		return fmt.Errorf("install Higress: %w", err)
	}
	return nil
}
