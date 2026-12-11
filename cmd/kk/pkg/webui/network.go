package webui

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

type probeHost struct {
	Name            string `json:"name"`
	Address         string `json:"address"`
	InternalAddress string `json:"internalAddress"`
	Port            int    `json:"port"`
	User            string `json:"user"`
	Password        string `json:"password"`
	PrivateKeyPath  string `json:"privateKeyPath"`
	PrivateKey      string `json:"privateKey"`
}

type hostInterface struct {
	Name          string   `json:"name"`
	MTU           int      `json:"mtu"`
	State         string   `json:"state"`
	Addrs         []string `json:"-"`
	CIDRs         []string `json:"cidrs"`
	MatchesNodeIP bool     `json:"matchesNodeIP"`
}

type probeHostError struct {
	Node    string `json:"node"`
	Address string `json:"address"`
	Error   string `json:"error"`
}

type probeInterfacesResponse struct {
	Node       string           `json:"node"`
	Interfaces []hostInterface  `json:"interfaces"`
	Errors     []probeHostError `json:"errors"`
}

const probeInterfacesScript = `ip -o link show | awk -F': ' '{split($2,a,"@"); name=a[1]; mtu=""; state=""; if (match($0, /mtu [0-9]+/)) mtu=substr($0, RSTART+4, RLENGTH-4); if (match($0, /state [A-Z]+/)) state=substr($0, RSTART+6, RLENGTH-6); print "LINK\t" name "\t" mtu "\t" state}'; ip -o -4 addr show | awk '{split($2,a,"@"); print "ADDR\t" a[1] "\t" $4}'`

func (s *Server) probeNetworkInterfaces(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Hosts []probeHost `json:"hosts"`
	}
	if !decode(w, r, &body) {
		return
	}
	if len(body.Hosts) == 0 || strings.TrimSpace(body.Hosts[0].Address) == "" {
		fail(w, http.StatusBadRequest, fmt.Errorf("请先填写第一台节点的地址"))
		return
	}
	host := body.Hosts[0]
	host.Name = strings.TrimSpace(host.Name)
	host.Address = strings.TrimSpace(host.Address)
	host.InternalAddress = strings.TrimSpace(host.InternalAddress)
	host.User = strings.TrimSpace(host.User)
	if host.Name == "" {
		host.Name = host.Address
	}
	if host.Port <= 0 {
		host.Port = 22
	}
	if host.User == "" {
		host.User = "root"
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	response := probeInterfacesResponse{
		Node: host.Name, Interfaces: []hostInterface{}, Errors: []probeHostError{},
	}
	ifaces, err := probeHostInterfacesSSH(ctx, host)
	if err != nil {
		response.Errors = append(response.Errors, probeHostError{Node: host.Name, Address: host.Address, Error: err.Error()})
	} else {
		for i, iface := range ifaces {
			for _, addr := range iface.Addrs {
				ip, _, err := net.ParseCIDR(addr)
				if err == nil && (ip.String() == host.Address || ip.String() == host.InternalAddress) {
					ifaces[i].MatchesNodeIP = true
					break
				}
			}
		}
		sort.Slice(ifaces, func(i, j int) bool {
			if ifaces[i].MatchesNodeIP != ifaces[j].MatchesNodeIP {
				return ifaces[i].MatchesNodeIP
			}
			if (ifaces[i].State == "UP") != (ifaces[j].State == "UP") {
				return ifaces[i].State == "UP"
			}
			return ifaces[i].Name < ifaces[j].Name
		})
		response.Interfaces = ifaces
	}
	sendJSON(w, http.StatusOK, response)
}

func probeHostInterfacesSSH(ctx context.Context, host probeHost) ([]hostInterface, error) {
	output, err := probeHostCommandSSH(ctx, host, probeInterfacesScript, "网卡")
	if err != nil {
		return nil, err
	}
	return parseIPOutput(output), nil
}

func probeHostCommandSSH(ctx context.Context, host probeHost, command, subject string) (string, error) {
	host.Address = strings.TrimSpace(host.Address)
	host.User = strings.TrimSpace(host.User)
	if host.Port <= 0 {
		host.Port = 22
	}
	if host.User == "" {
		host.User = "root"
	}
	auths, err := buildSSHAuthMethods(host)
	if err != nil {
		return "", err
	}
	if len(auths) == 0 {
		return "", fmt.Errorf("未提供 SSH 密码或私钥")
	}
	cfg := &ssh.ClientConfig{
		User:            host.User,
		Auth:            auths,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         8 * time.Second,
	}
	addr := net.JoinHostPort(host.Address, strconv.Itoa(host.Port))
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return "", fmt.Errorf("连接 %s 失败：%w", addr, err)
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = rawConn.Close()
		case <-done:
		}
	}()
	defer close(done)

	c, chans, reqs, err := ssh.NewClientConn(rawConn, addr, cfg)
	if err != nil {
		_ = rawConn.Close()
		return "", fmt.Errorf("SSH 认证失败：%w", err)
	}
	client := ssh.NewClient(c, chans, reqs)
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		return "", fmt.Errorf("打开 SSH 会话失败：%w", err)
	}
	defer session.Close()

	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr
	if err := session.Run(command); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return "", fmt.Errorf("读取%s失败：%s", subject, msg)
		}
		return "", fmt.Errorf("读取%s失败：%w", subject, err)
	}
	return stdout.String(), nil
}

func buildSSHAuthMethods(host probeHost) ([]ssh.AuthMethod, error) {
	var auths []ssh.AuthMethod
	if key := strings.TrimSpace(host.PrivateKey); key != "" {
		signer, err := ssh.ParsePrivateKey([]byte(key))
		if err != nil {
			return nil, fmt.Errorf("解析内联私钥失败：%w", err)
		}
		auths = append(auths, ssh.PublicKeys(signer))
	}
	if keyPath := strings.TrimSpace(host.PrivateKeyPath); keyPath != "" {
		expanded := expandHome(keyPath)
		raw, err := os.ReadFile(expanded)
		if err != nil {
			return nil, fmt.Errorf("读取私钥文件失败：%w", err)
		}
		signer, err := ssh.ParsePrivateKey(raw)
		if err != nil {
			return nil, fmt.Errorf("解析私钥文件失败：%w", err)
		}
		auths = append(auths, ssh.PublicKeys(signer))
	}
	if host.Password != "" {
		pw := host.Password
		auths = append(auths,
			ssh.Password(pw),
			ssh.KeyboardInteractive(func(user, instruction string, questions []string, echos []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range questions {
					answers[i] = pw
				}
				return answers, nil
			}),
		)
	}
	if len(auths) == 0 {
		for _, candidate := range []string{"~/.ssh/id_ed25519", "~/.ssh/id_rsa"} {
			if raw, err := os.ReadFile(expandHome(candidate)); err == nil {
				if signer, err := ssh.ParsePrivateKey(raw); err == nil {
					auths = append(auths, ssh.PublicKeys(signer))
				}
			}
		}
	}
	return auths, nil
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~"))
		}
	}
	return path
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

func parseIPOutput(raw string) []hostInterface {
	byName := make(map[string]*hostInterface)
	order := make([]string, 0)
	ensure := func(name string) *hostInterface {
		if existing, ok := byName[name]; ok {
			return existing
		}
		item := &hostInterface{Name: name}
		byName[name] = item
		order = append(order, name)
		return item
	}
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Split(strings.TrimSpace(line), "\t")
		if len(fields) < 2 {
			continue
		}
		kind := fields[0]
		name := strings.TrimSpace(fields[1])
		if isIgnoredInterface(name) {
			continue
		}
		switch kind {
		case "LINK":
			item := ensure(name)
			if len(fields) >= 3 && fields[2] != "" {
				if mtu, err := strconv.Atoi(strings.TrimSpace(fields[2])); err == nil && mtu > 0 {
					item.MTU = mtu
				}
			}
			if len(fields) >= 4 && fields[3] != "" {
				item.State = strings.ToUpper(strings.TrimSpace(fields[3]))
			}
		case "ADDR":
			if len(fields) < 3 {
				continue
			}
			addrStr := strings.TrimSpace(fields[2])
			ip, ipNet, err := net.ParseCIDR(addrStr)
			if err != nil || ip == nil || ip.IsLoopback() {
				continue
			}
			item := ensure(name)
			item.Addrs = append(item.Addrs, addrStr)
			if ipNet != nil {
				item.CIDRs = append(item.CIDRs, ipNet.String())
			}
		}
	}
	out := make([]hostInterface, 0, len(order))
	for _, name := range order {
		out = append(out, *byName[name])
	}
	return out
}
