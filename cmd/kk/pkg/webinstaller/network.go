package webinstaller

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
)

type hostInterface struct {
	Name          string   `json:"name"`
	MTU           int      `json:"mtu"`
	State         string   `json:"state"`
	CIDRs         []string `json:"cidrs"`
	MatchesNodeIP bool     `json:"matchesNodeIP"`
}

func networkInterfaces(w http.ResponseWriter, ctx context.Context, hosts, saved []api.HostCfg) {
	if len(hosts) == 0 {
		writeError(w, 400, "nodes_required")
		return
	}
	interfaces, err := readInterfaces(ctx, hosts[0], saved)
	if err != nil {
		writeError(w, 422, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"interfaces": interfaces})
}

func readInterfaces(ctx context.Context, host api.HostCfg, saved []api.HostCfg) ([]hostInterface, error) {
	out, err := probeNodeCommand(ctx, host, saved, "ip -j address show")
	if err != nil {
		return nil, fmt.Errorf("network_probe_failed")
	}
	var links []struct {
		Name      string `json:"ifname"`
		MTU       int    `json:"mtu"`
		State     string `json:"operstate"`
		Addresses []struct {
			Family    string `json:"family"`
			Local     string `json:"local"`
			PrefixLen int    `json:"prefixlen"`
		} `json:"addr_info"`
	}
	if err := json.Unmarshal([]byte(out), &links); err != nil {
		return nil, fmt.Errorf("network_probe_failed")
	}
	interfaces := []hostInterface{}
	for _, link := range links {
		if isIgnoredInterface(link.Name) {
			continue
		}
		item := hostInterface{Name: link.Name, MTU: link.MTU, State: link.State, CIDRs: []string{}}
		for _, addr := range link.Addresses {
			if addr.Family != "inet" {
				continue
			}
			ip, subnet, err := net.ParseCIDR(fmt.Sprintf("%s/%d", addr.Local, addr.PrefixLen))
			if err != nil || ip.IsLoopback() {
				continue
			}
			item.CIDRs = append(item.CIDRs, subnet.String())
			if addr.Local == host.Address || addr.Local == host.InternalAddress {
				item.MatchesNodeIP = true
			}
		}
		interfaces = append(interfaces, item)
	}
	sort.Slice(interfaces, func(i, j int) bool {
		a, b := interfaces[i], interfaces[j]
		if a.MatchesNodeIP != b.MatchesNodeIP {
			return a.MatchesNodeIP
		}
		if (a.State == "UP") != (b.State == "UP") {
			return a.State == "UP"
		}
		return a.Name < b.Name
	})
	return interfaces, nil
}

func isIgnoredInterface(name string) bool {
	if name == "" || name == "lo" || name == "docker0" || name == "cni0" || name == "nodelocaldns" || name == "kube-ipvs0" {
		return true
	}
	for _, prefix := range []string{
		"veth", "cali", "flannel.", "virbr", "br-", "kube-ipvs",
		"genev_sys_", "ovn-", "kcn", "tunl", "cilium", "lxc", "podman", "vxlan", "wg",
	} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}
