package webinstaller

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/logger"
	"github.com/kubesphere/kubekey/v3/util/osrelease"
	"github.com/sirupsen/logrus"
)

// Web preflight runs before the native runtime initializes its logger.
var probeLogger sync.Once

type Probe func(context.Context, api.HostCfg, bool, string) (string, error)

func connectProbe(ctx context.Context, host api.HostCfg) (*connector.Runner, func(), error) {
	dialer := connector.NewDialer()
	remote := &connector.BaseHost{Name: host.Name, Address: host.Address, Port: host.Port, User: host.User,
		Password: host.Password, PrivateKey: host.PrivateKey, PrivateKeyPath: host.PrivateKeyPath, Timeout: *host.Timeout}
	probeLogger.Do(func() {
		if logger.Log == nil {
			logger.Log = &logger.KubeKeyLog{FieldLogger: logrus.New()}
		}
	})
	conn, err := dialer.Connect(remote)
	if err != nil {
		return nil, nil, err
	}
	stop := context.AfterFunc(ctx, conn.Close)
	return &connector.Runner{Host: remote, Conn: conn}, func() {
		stop()
		dialer.Close(remote)
	}, nil
}

// checkNode uses one native SSH connection for all commands in this step.
func checkNode(ctx context.Context, stage int, host api.HostCfg, spec *api.ClusterSpec, req installRequest, probe Probe,
	add func(node, check, severity, evidence, remedy string)) {
	read := probe
	if read == nil {
		runner, closeProbe, err := connectProbe(ctx, host)
		if err != nil {
			add(host.Name, "ssh", "Error", err.Error(), "检查 SSH 地址及凭据")
			return
		}
		defer closeProbe()
		read = func(ctx context.Context, _ api.HostCfg, sudo bool, cmd string) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			if sudo {
				return runner.SudoCmd(cmd, false)
			}
			return runner.Cmd(cmd, false)
		}
	}
	run := func(check, command string, sudo bool) (string, bool) {
		s, err := read(ctx, host, sudo, command)
		if err != nil {
			evidence := err.Error()
			for _, secret := range []string{host.Password, host.PrivateKey} {
				if secret != "" {
					evidence = strings.ReplaceAll(evidence, secret, "[REDACTED]")
				}
			}
			add(host.Name, check, "Error", evidence, "检查 SSH、sudo 和所需系统工具")
			return "", false
		}
		return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")), true
	}
	if stage == 1 {
		if _, ok := run("ssh", "true", false); ok {
			add(host.Name, "SSH", "Info", "连接成功", "")
		}
		return
	}
	if _, ok := run("sudo", "true", true); ok {
		add(host.Name, "sudo", "Info", "提权成功", "")
	}
	if s, ok := run("system", "uname -s; uname -m; uname -r; cat /etc/os-release", false); ok {
		lines := strings.SplitN(s, "\n", 4)
		if len(lines) != 4 || lines[0] != "Linux" || (lines[1] != "x86_64" && lines[1] != "aarch64") {
			add(host.Name, "system", "Error", s, "使用受支持的 Linux 和 CPU 架构")
		} else {
			release := osrelease.Parse(lines[3])
			arch := map[string]string{"x86_64": "amd64", "aarch64": "arm64"}[lines[1]]
			if release.ID == "" || release.VersionID == "" {
				add(host.Name, "system", "Error", "缺少系统 ID 或 VERSION_ID", "检查 /etc/os-release")
			} else if host.Arch != arch {
				add(host.Name, "system", "Error", "实际架构 "+arch+" 与配置 "+host.Arch+" 不符", "核对节点 arch")
			} else {
				add(host.Name, "system", "Info", s, "")

			}
		}
	}
	before := time.Now()
	if s, ok := run("clock", "date +%s", false); ok {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			add(host.Name, "clock", "Error", "无法解析节点时间", "检查节点时间")
		} else {
			delta := time.Since(time.Unix(n, 0))
			if delta < 0 {
				delta = -delta
			}
			if delta > 5*time.Minute+time.Since(before) {
				add(host.Name, "clock", "Warn", delta.Round(time.Second).String(), "同步节点时间")
			}
		}
	}
	ports := append(defaultPorts(spec, host.Name, req.InitializeRegistry), req.Ports[host.Name]...)
	checked := map[int]bool{}
	for _, port := range ports {
		if checked[port] {
			continue
		}
		checked[port] = true
		if port < 1 || port > 65535 {
			add(host.Name, "port", "Error", fmt.Sprint(port), "检查端口配置")
			continue
		}
		if s, ok := run("port", fmt.Sprintf("ss -H -lntu '( sport = :%d )'", port), false); ok && s != "" {
			add(host.Name, "port", "Error", fmt.Sprintf("%d: %s", port, s), "释放端口")
		}
	}
}

func hasRole(spec *api.ClusterSpec, name, role string) bool {
	for _, entry := range spec.RoleGroups[role] {
		if entry == name {
			return true
		}
		open, close := strings.IndexByte(entry, '['), strings.IndexByte(entry, ']')
		if open < 0 || close != len(entry)-1 || !strings.HasPrefix(name, entry[:open]) {
			continue
		}
		start, end, ok := strings.Cut(entry[open+1:close], ":")
		if !ok {
			continue
		}
		first, e1 := strconv.Atoi(start)
		last, e2 := strconv.Atoi(end)
		n, e3 := strconv.Atoi(strings.TrimPrefix(name, entry[:open]))
		if e1 == nil && e2 == nil && e3 == nil && n >= first && n <= last {
			return true
		}
	}
	return false
}
func defaultPorts(spec *api.ClusterSpec, name string, initializeRegistry bool) []int {
	var ports []int
	control := hasRole(spec, name, "master") || hasRole(spec, name, "control-plane")
	if control || hasRole(spec, name, "worker") {
		ports = append(ports, 10250)
	}
	if control {
		ports = append(ports, 6443, 10257, 10259)
	}
	if hasRole(spec, name, "etcd") {
		ports = append(ports, spec.Etcd.GetPort(), spec.Etcd.GetPeerPort())
	}
	if initializeRegistry && hasRole(spec, name, "registry") {
		ports = append(ports, 443)
	}
	return ports
}
