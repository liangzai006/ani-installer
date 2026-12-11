/*
Copyright 2026 The KubeSphere Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at http://www.apache.org/licenses/LICENSE-2.0
*/

package network

import (
	"embed"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"text/template"

	sprig "github.com/Masterminds/sprig/v3"
	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/util"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/images"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/localexec"
	versionutil "k8s.io/apimachinery/pkg/util/version"
)

//go:embed kcn/*.yaml
var kcnFiles embed.FS

var kcnInterfaceName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,14}$`)

func kcnPrefix(value string) (netip.Prefix, error) {
	p, err := netip.ParsePrefix(value)
	if err != nil || !p.Addr().Is4() || p != p.Masked() {
		return netip.Prefix{}, fmt.Errorf("KCN requires a canonical IPv4 CIDR: %q", value)
	}
	return p, nil
}

func kcnContains(networks []netip.Prefix, p netip.Prefix) bool {
	for _, n := range networks {
		if n.Bits() <= p.Bits() && n.Contains(p.Addr()) {
			return true
		}
	}
	return false
}

// validateKCN checks configuration before modifying any nodes.
func validateKCN(cluster *api.ClusterSpec, nodes, masters []connector.Host) error {
	cfg := cluster.Network.KCN
	if cfg.EnableKCNGateway() {
		version, err := versionutil.ParseSemantic(cluster.Kubernetes.Version)
		if err != nil || version.LessThan(versionutil.MustParseSemantic("v1.30.0")) {
			return fmt.Errorf("KCN Gateway requires Kubernetes v1.30 or later for admissionregistration.k8s.io/v1")
		}
	}
	if cluster.Registry.PrivateRegistry != "" && cluster.Registry.NamespaceOverride != "" {
		return fmt.Errorf("KCN does not yet support registry.namespaceOverride with artifact image push")
	}
	if cluster.Network.EnableMultusCNI() && cluster.Kubernetes.ContainerManager != common.Containerd {
		return fmt.Errorf("KCN Multus thick currently requires containerd")
	}
	if !kcnInterfaceName.MatchString(cfg.ManagementInterface) {
		return fmt.Errorf("KCN managementInterface must be a valid interface name")
	}
	if cfg.MTU != 0 && (cfg.MTU < 576 || cfg.MTU > 9000) {
		return fmt.Errorf("KCN mtu must be between 576 and 9000")
	}
	seen := map[string]bool{}
	for _, dev := range cfg.ManagedDevices {
		if !kcnInterfaceName.MatchString(dev) || dev == cfg.ManagementInterface || seen[dev] {
			return fmt.Errorf("invalid or duplicate KCN managed device %q", dev)
		}
		seen[dev] = true
	}
	if len(nodes) == 0 || len(masters) == 0 {
		return fmt.Errorf("KCN requires Kubernetes nodes and at least one control-plane node")
	}
	pod, err := kcnPrefix(cluster.Network.KubePodsCIDR)
	if err != nil {
		return err
	}
	service, err := kcnPrefix(cluster.Network.KubeServiceCIDR)
	if err != nil {
		return err
	}
	if pod.Bits() > 30 || service.Bits() > 30 {
		return fmt.Errorf("KCN pod and service CIDRs must contain at least four addresses")
	}
	if pod.Contains(service.Addr()) || service.Contains(pod.Addr()) {
		return fmt.Errorf("KCN pod and service networks overlap")
	}
	if cluster.Kubernetes.EnableNodelocaldns() {
		dns := netip.MustParseAddr(cluster.ClusterDNS())
		if pod.Contains(dns) || service.Contains(dns) {
			return fmt.Errorf("KCN NodeLocalDNS address overlaps pod or service network")
		}
	}
	if len(cfg.EncapNetworks) == 0 || len(cfg.IntranetNetworks) == 0 {
		return fmt.Errorf("KCN encapNetworks and intranetNetworks are required")
	}
	var encap, intranet []netip.Prefix
	for _, entry := range cfg.EncapNetworks {
		p, err := kcnPrefix(entry)
		if err != nil {
			return err
		}
		encap = append(encap, p)
	}
	for _, entry := range cfg.IntranetNetworks {
		p, err := kcnPrefix(entry)
		if err != nil {
			return err
		}
		intranet = append(intranet, p)
	}
	if !kcnContains(intranet, pod) || !kcnContains(intranet, service) {
		return fmt.Errorf("KCN intranetNetworks must cover pod and service CIDRs")
	}
	for _, p := range encap {
		if pod.Contains(p.Addr()) || p.Contains(pod.Addr()) || service.Contains(p.Addr()) || p.Contains(service.Addr()) {
			return fmt.Errorf("KCN encap network %s overlaps pod or service network", p)
		}
		if !kcnContains(intranet, p) {
			return fmt.Errorf("KCN intranetNetworks must cover encap network %s", p)
		}
		if cluster.Kubernetes.EnableNodelocaldns() && p.Contains(netip.MustParseAddr(cluster.ClusterDNS())) {
			return fmt.Errorf("KCN NodeLocalDNS address overlaps encap network %s", p)
		}
	}
	seenAddresses := map[netip.Addr]bool{}
	for _, node := range nodes {
		addr, err := netip.ParseAddr(node.GetInternalIPv4Address())
		if err != nil || !addr.Is4() {
			return fmt.Errorf("KCN node %s requires an internal IPv4 address", node.GetName())
		}
		if seenAddresses[addr] {
			return fmt.Errorf("KCN nodes must not share internal IPv4 address %s", addr)
		}
		seenAddresses[addr] = true
		if pod.Contains(addr) || service.Contains(addr) {
			return fmt.Errorf("KCN node %s overlaps pod or service CIDR", node.GetName())
		}
		if !kcnContains(encap, netip.PrefixFrom(addr, 32)) {
			return fmt.Errorf("KCN node %s is outside encapNetworks", node.GetName())
		}
	}
	return nil
}

type validateKCNAction struct{ common.KubeAction }

func (a *validateKCNAction) Execute(runtime connector.Runtime) error {
	return validateKCN(a.KubeConf.Cluster, runtime.GetHostsByRole(common.K8s), runtime.GetHostsByRole(common.Master))
}

type checkKCNInterfaces struct{ common.KubeAction }

func (a *checkKCNInterfaces) Execute(runtime connector.Runtime) error {
	cfg := a.KubeConf.Cluster.Network.KCN
	// Interface names have already been checked by validateKCN.
	iface := cfg.ManagementInterface
	commands := []string{fmt.Sprintf("test -d /sys/class/net/%s", iface), fmt.Sprintf("ip -o -4 addr show dev %s | grep -Fq -- '%s/'", iface, runtime.RemoteHost().GetInternalIPv4Address())}
	for _, dev := range cfg.ManagedDevices {
		commands = append(commands, fmt.Sprintf("test -d /sys/class/net/%s", dev), fmt.Sprintf("! ip -o addr show dev %s | grep -Eq ' inet6? '", dev), fmt.Sprintf("! ip route show default | grep -Eq '(^| )dev %s( |$)'", dev), fmt.Sprintf("! ip -6 route show default | grep -Eq '(^| )dev %s( |$)'", dev))
	}
	if _, err := runtime.GetRunner().SudoCmd(strings.Join(commands, " && "), true); err != nil {
		return fmt.Errorf("KCN interface preflight failed on %s: %w", runtime.RemoteHost().GetName(), err)
	}
	runner := runtime.GetRunner()
	if cfg.MTU > 0 {
		output, err := runner.SudoCmd(fmt.Sprintf("cat /sys/class/net/%s/mtu", iface), false)
		if err != nil {
			return fmt.Errorf("read KCN interface MTU: %w", err)
		}
		mtu, err := strconv.Atoi(strings.TrimSpace(output))
		if err != nil || mtu < cfg.MTU {
			return fmt.Errorf("KCN interface %s MTU %q is below the configured MTU %d", iface, strings.TrimSpace(output), cfg.MTU)
		}
	}
	listing, err := runner.SudoCmd("if test -d /etc/cni/net.d; then ls -1 /etc/cni/net.d; fi", false)
	if err != nil {
		return err
	}
	files := strings.Fields(listing)
	if err := validateCNIFileNames(files, a.KubeConf.Cluster.Network.EnableMultusCNI()); err != nil {
		return fmt.Errorf("KCN preflight on %s: %w", runtime.RemoteHost().GetName(), err)
	}
	var primary, shim string
	var hasPrimary, hasShim bool
	for _, name := range files {
		switch name {
		case multusPrimary:
			hasPrimary = true
			primary, err = runner.SudoCmd("cat /etc/cni/net.d/"+multusPrimary, false)
		case multusShim:
			hasShim = true
			shim, err = runner.SudoCmd("cat /etc/cni/net.d/"+multusShim, false)
		}
		if err != nil {
			return err
		}
	}
	if hasShim && shim == "" {
		return fmt.Errorf("KCN preflight on %s: existing Multus CNI configuration is empty", runtime.RemoteHost().GetName())
	}
	if hasPrimary || hasShim {
		if err := validateMultusCNI(files, []byte(primary), []byte(shim)); err != nil {
			return fmt.Errorf("KCN preflight on %s: %w", runtime.RemoteHost().GetName(), err)
		}
	}
	return nil
}

func kcnTemplate(name, file string) *template.Template {
	content, err := kcnFiles.ReadFile(file)
	if err != nil {
		panic(err)
	}
	return template.Must(template.New(name).Funcs(sprig.TxtFuncMap()).Parse(string(content)))
}

func kcnValues(runtime connector.ModuleRuntime, conf *common.KubeConf) util.Data {
	return kcnValuesForHosts(runtime, conf, runtime.GetHostsByRole(common.K8s), runtime.GetHostsByRole(common.Master))
}

func kcnValuesForHosts(runtime connector.ModuleRuntime, conf *common.KubeConf, nodes, masters []connector.Host) util.Data {
	cfg := conf.Cluster.Network.KCN
	if len(masters) == 0 {
		return util.Data{}
	}
	addresses := []string{masters[0].GetInternalIPv4Address()}
	others := []string{}
	for _, node := range nodes {
		if node.GetInternalIPv4Address() != addresses[0] {
			others = append(others, node.GetInternalIPv4Address())
		}
	}
	sort.Strings(others)
	addresses = append(addresses, others...)
	replicas := len(masters)
	if replicas > 3 {
		replicas = 3
	}
	network := map[string]interface{}{"podCIDR": conf.Cluster.Network.KubePodsCIDR, "serviceCIDR": conf.Cluster.Network.KubeServiceCIDR, "encapNetworks": cfg.EncapNetworks, "intranetNetworks": cfg.IntranetNetworks, "managedDevices": cfg.ManagedDevices}
	if cfg.MTU > 0 {
		network["mtu"] = cfg.MTU
	}
	return util.Data{"Values": map[string]interface{}{
		"clusterName": conf.ClusterName, "image": images.GetImage(runtime, conf, "kcn").ImageName(), "replicas": replicas,
		"nodeAddresses": addresses, "network": network,
		"multus": map[string]interface{}{"enabled": conf.Cluster.Network.EnableMultusCNI()}, "nodeLocalDNS": map[string]interface{}{"enabled": conf.Cluster.Kubernetes.EnableNodelocaldns(), "ip": conf.Cluster.ClusterDNS()},
	}}
}

func kcnRemainingHosts(hosts []connector.Host, removed string) []connector.Host {
	var remaining []connector.Host
	for _, host := range hosts {
		if host.GetName() != removed {
			remaining = append(remaining, host)
		}
	}
	return remaining
}

type validateKCNRemoval struct{ common.KubeAction }

func (a *validateKCNRemoval) Execute(runtime connector.Runtime) error {
	nodes := runtime.GetHostsByRole(common.K8s)
	remaining := kcnRemainingHosts(nodes, a.KubeConf.Arg.NodeName)
	if len(remaining) == len(nodes) {
		return fmt.Errorf("KCN removal target %q is not a configured Kubernetes node", a.KubeConf.Arg.NodeName)
	}
	masters := kcnRemainingHosts(runtime.GetHostsByRole(common.Master), a.KubeConf.Arg.NodeName)
	return validateKCN(a.KubeConf.Cluster, remaining, masters)
}

type prepareKCNNode struct{ common.KubeAction }

func (a *prepareKCNNode) Execute(runtime connector.Runtime) error {
	_, err := runtime.GetRunner().SudoCmd("printf '%s\\n' 'net.ipv4.conf.default.rp_filter=0' > /etc/sysctl.d/99-ani-kcn.conf && sysctl -w net.ipv4.conf.default.rp_filter=0", true)
	return err
}

type deployKCNAction struct{ common.KubeAction }

func (a *deployKCNAction) Execute(runtime connector.Runtime) error {
	if a.KubeConf.Cluster.Kubernetes.EnableNodelocaldns() {
		out, err := runtime.GetRunner().SudoCmd("/usr/local/bin/kubectl -n kcn-system get configmap kcn-config --ignore-not-found -o json", false)
		if err != nil {
			return fmt.Errorf("check existing KCN NodeLocalDNS configuration: %w", err)
		}
		if err := validateExistingKCNLocalDNS(out, a.KubeConf.Cluster.ClusterDNS()); err != nil {
			return err
		}
	}
	cmds := []string{
		"/usr/local/bin/kubectl create namespace kcn-system --dry-run=client -o yaml | /usr/local/bin/kubectl apply -f -",
		"/usr/local/bin/kubectl apply --server-side -f /etc/kubernetes/kcn-crds.yaml",
		"/usr/local/bin/kubectl wait --for=condition=Established --timeout=180s -f /etc/kubernetes/kcn-crds.yaml",
		"/usr/local/bin/kubectl label nodes -l node-role.kubernetes.io/control-plane networking.kubercloud.com/role=master --overwrite",
		"/usr/local/bin/kubectl apply --server-side --force-conflicts -f /etc/kubernetes/kcn.yaml",
		"/usr/local/bin/kubectl rollout status deployment/kcn-controller -n kcn-system --timeout=600s",
		"/usr/local/bin/kubectl rollout status deployment/kcn-ovn-central -n kcn-system --timeout=600s",
		"/usr/local/bin/kubectl rollout status daemonset/kcn-cni-ds -n kcn-system --timeout=600s",
		"/usr/local/bin/kubectl rollout status daemonset/kcn-ovs-ds -n kcn-system --timeout=600s",
	}
	for _, cmd := range cmds {
		if _, err := runtime.GetRunner().SudoCmd(cmd, true); err != nil {
			return fmt.Errorf("KCN deployment failed: %w", err)
		}
	}
	if a.KubeConf.Cluster.Kubernetes.EnableNodelocaldns() {
		if _, err := runtime.GetRunner().SudoCmd("/usr/local/bin/kubectl -n kube-system rollout status daemonset/nodelocaldns --timeout=300s", true); err != nil {
			return fmt.Errorf("NodeLocalDNS rollout: %w", err)
		}
	}
	if _, err := runtime.GetRunner().SudoCmd("/usr/local/bin/kubectl wait nodes --all --for=condition=Ready --timeout=600s", true); err != nil {
		return fmt.Errorf("KCN node readiness: %w", err)
	}
	return nil
}

type checkKCNNode struct{ common.KubeAction }

func (a *checkKCNNode) Execute(runtime connector.Runtime) error {
	runner := runtime.GetRunner()
	primary, err := runner.SudoCmd("cat /etc/cni/net.d/"+multusPrimary, false)
	if err != nil {
		return err
	}
	if err := validateMultusCNI([]string{multusPrimary}, []byte(primary), nil); err != nil {
		return err
	}
	macOutput, err := localexec.New(runtime).Cmd(fmt.Sprintf("kubectl -n kcn-system get vnic %q -o jsonpath='{.spec.macAddress}'", "node."+runtime.RemoteHost().GetName()), false)
	if err != nil {
		return fmt.Errorf("read KCN node MAC: %w", err)
	}
	mac, err := net.ParseMAC(strings.TrimSpace(macOutput))
	if err != nil {
		return fmt.Errorf("parse KCN node MAC: %w", err)
	}
	// Kubelet serving certificates are approved after networking; use the native CRI client here.
	container, err := runner.SudoCmd("crictl ps --name kcn-cni-server --label io.kubernetes.pod.namespace=kcn-system -q", false)
	if err != nil {
		return err
	}
	command := fmt.Sprintf("crictl exec %q ovs-vsctl set Interface ovn0 'mac=\"%s\"'", strings.TrimSpace(container), mac.String())
	// SudoCmd wraps the command in double quotes; preserve the quotes required by OVS.
	command = strings.ReplaceAll(command, `"`, `\"`)
	if _, err := runner.SudoCmd(command, true); err != nil {
		return fmt.Errorf("configure KCN node MAC: %w", err)
	}
	_, err = runner.SudoCmd("test -e /sys/class/net/ovn0 && sysctl -w net.ipv4.conf.ovn0.rp_filter=0", true)
	return err
}
