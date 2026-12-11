package webinstaller

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"golang.org/x/crypto/ssh"
)

type Finding struct {
	Node     string `json:"node,omitempty"`
	Check    string `json:"check"`
	Severity string `json:"severity"`
	Evidence string `json:"evidence"`
	Remedy   string `json:"remedy,omitempty"`
}
type PreflightOptions struct {
	Artifact           string
	StorageMode        string
	Ports              map[string][]int
	MaxClockSkew       time.Duration
	InitializeRegistry bool
}
type Probe func(context.Context, api.HostCfg, string) (string, error)

// Preflight only issues read commands. It does not create a KubeRuntime.
func Preflight(ctx context.Context, cluster *api.Cluster, options PreflightOptions, probe Probe) []Finding {
	if probe == nil {
		probe = ProbeSSH
	}
	var out []Finding
	add := func(node, check, severity, evidence, remedy string) {
		out = append(out, Finding{node, check, severity, evidence, remedy})
	}
	if err := CheckArtifact(options.Artifact); err != nil {
		add("", "artifact", "Error", err.Error(), "检查离线包及镜像材料")
	}
	skew := options.MaxClockSkew
	if skew == 0 {
		skew = 5 * time.Minute
	}
	for _, host := range cluster.Spec.Hosts {
		run := func(check, command string) (string, bool) {
			s, err := probe(ctx, host, command)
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
			return strings.TrimSpace(s), true
		}
		if _, ok := run("ssh", "true"); !ok {
			continue
		}
		run("sudo", "sudo -n true")
		if s, ok := run("system", "uname -s; uname -m; uname -r; cat /etc/os-release"); ok {
			lines := strings.Split(s, "\n")
			if len(lines) < 3 || lines[0] != "Linux" || (lines[1] != "x86_64" && lines[1] != "aarch64") {
				add(host.Name, "system", "Error", s, "使用受支持的 Linux 和 CPU 架构")
			} else {
				add(host.Name, "system", "Info", s, "")
			}
		}
		before := time.Now()
		if s, ok := run("clock", "date +%s"); ok {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				add(host.Name, "clock", "Error", "无法解析节点时间", "检查节点时间")
			} else {
				delta := time.Since(time.Unix(n, 0))
				if delta < 0 {
					delta = -delta
				}
				if delta > skew+time.Since(before) {
					add(host.Name, "clock", "Warn", delta.Round(time.Second).String(), "同步节点时间")
				}
			}
		}
		ports := append(defaultPorts(&cluster.Spec, host.Name, options.InitializeRegistry), options.Ports[host.Name]...)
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
			if s, ok := run("port", fmt.Sprintf("ss -H -lntu '( sport = :%d )'", port)); ok && s != "" {
				add(host.Name, "port", "Error", fmt.Sprintf("%d: %s", port, s), "释放端口")
			}
		}
		if options.StorageMode == "ceph" {
			for _, node := range cluster.Spec.Storage.Ceph.Nodes {
				if node.Name != host.Name {
					continue
				}
				for _, dev := range node.Devices {
					quoted := "'" + strings.ReplaceAll(dev, "'", "'\\''") + "'"
					ls, ok := run("ceph-disk", "lsblk --json -p -o NAME,TYPE,FSTYPE,MOUNTPOINTS -- "+quoted)
					if !ok {
						continue
					}
					var data struct {
						Blockdevices []struct {
							Type        string            `json:"type"`
							FSType      *string           `json:"fstype"`
							Mountpoints []any             `json:"mountpoints"`
							Children    []json.RawMessage `json:"children"`
						} `json:"blockdevices"`
					}
					if json.Unmarshal([]byte(ls), &data) != nil || len(data.Blockdevices) != 1 {
						add(host.Name, "ceph-disk", "Error", dev+": 无法解析磁盘信息", "检查数据盘")
						continue
					}
					d := data.Blockdevices[0]
					occupied := d.Type != "disk" || d.FSType != nil && *d.FSType != "" || len(d.Children) > 0
					for _, v := range d.Mountpoints {
						if v != nil && v != "" {
							occupied = true
						}
					}
					sig, ok := run("ceph-disk", "sudo -n wipefs --no-act --json -- "+quoted)
					if !ok {
						continue
					}
					var signatures struct {
						Signatures []json.RawMessage `json:"signatures"`
					}
					if json.Unmarshal([]byte(sig), &signatures) != nil {
						add(host.Name, "ceph-disk", "Error", dev+": 无法解析签名", "检查 wipefs 输出")
						continue
					}
					if occupied || len(signatures.Signatures) > 0 {
						add(host.Name, "ceph-disk", "Error", dev+": 磁盘非空", "使用空数据盘")
					}
				}
			}
		}
	}
	return out
}

func defaultPorts(spec *api.ClusterSpec, name string, initializeRegistry bool) []int {
	hasRole := func(role string) bool {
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
	var ports []int
	control := hasRole("master") || hasRole("control-plane")
	if control || hasRole("worker") {
		ports = append(ports, 10250)
	}
	if control {
		ports = append(ports, 6443, 10257, 10259)
	}
	if hasRole("etcd") {
		ports = append(ports, spec.Etcd.GetPort(), spec.Etcd.GetPeerPort())
	}
	if initializeRegistry && hasRole("registry") {
		ports = append(ports, 443)
	}
	return ports
}

// ProbeSSH follows the existing webui SSH probing approach and never invokes sudo interactively.
func ProbeSSH(ctx context.Context, host api.HostCfg, command string) (string, error) {
	var auth []ssh.AuthMethod
	if host.PrivateKey != "" {
		signer, err := ssh.ParsePrivateKey([]byte(host.PrivateKey))
		if err != nil {
			return "", err
		}
		auth = append(auth, ssh.PublicKeys(signer))
	}
	if host.PrivateKeyPath != "" {
		keyPath := host.PrivateKeyPath
		if strings.HasPrefix(keyPath, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				keyPath = filepath.Join(home, keyPath[2:])
			}
		}
		b, err := os.ReadFile(keyPath)
		if err != nil {
			return "", err
		}
		signer, err := ssh.ParsePrivateKey(b)
		if err != nil {
			return "", err
		}
		auth = append(auth, ssh.PublicKeys(signer))
	}
	if host.Password != "" {
		auth = append(auth, ssh.Password(host.Password), ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
			answers := make([]string, len(questions))
			for i := range answers {
				answers[i] = host.Password
			}
			return answers, nil
		}))
	}
	if len(auth) == 0 {
		if home, err := os.UserHomeDir(); err == nil {
			for _, name := range []string{"id_ed25519", "id_rsa"} {
				if b, err := os.ReadFile(filepath.Join(home, ".ssh", name)); err == nil {
					if signer, err := ssh.ParsePrivateKey(b); err == nil {
						auth = append(auth, ssh.PublicKeys(signer))
					}
				}
			}
		}
	}
	port := host.Port
	if port == 0 {
		port = 22
	}
	user := host.User
	if user == "" {
		user = "root"
	}
	addr := net.JoinHostPort(host.Address, strconv.Itoa(port))
	d := net.Dialer{Timeout: 8 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			conn.Close()
		case <-done:
		}
	}()
	_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, &ssh.ClientConfig{User: user, Auth: auth, HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: 8 * time.Second})
	if err != nil {
		return "", err
	}
	_ = conn.SetDeadline(time.Time{})
	client := ssh.NewClient(c, chans, reqs)
	defer client.Close()
	session, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()
	b, err := session.Output(command)
	return string(b), err
}

// CheckArtifact hashes OCI blobs while streaming the gzip tar; no files are extracted.
func CheckArtifact(filename string) error {
	f, err := os.Open(filepath.Clean(filename))
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	blobs := map[string]bool{}
	metadata := map[string][]string{}
	var idx []byte
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(path.Clean(h.Name), "./")
		if strings.HasSuffix(name, "images/index.json") {
			idx, err = io.ReadAll(tr)
			if err != nil {
				return err
			}
			continue
		}
		const marker = "images/blobs/sha256/"
		if i := strings.Index(name, marker); i >= 0 {
			expected := name[i+len(marker):]
			hash := sha256.New()
			var data bytes.Buffer
			var dst io.Writer = hash
			if h.Size <= 16<<20 {
				dst = io.MultiWriter(hash, &data)
			}
			if _, err = io.Copy(dst, tr); err != nil {
				return err
			}
			actual := hex.EncodeToString(hash.Sum(nil))
			if actual != expected {
				return fmt.Errorf("OCI blob 摘要不匹配: %s", expected)
			}
			blobs["sha256:"+actual] = true
			var manifest struct {
				Manifests []struct {
					Digest string `json:"digest"`
				} `json:"manifests"`
				Layers []struct {
					Digest string `json:"digest"`
				} `json:"layers"`
				Config struct {
					Digest string `json:"digest"`
				} `json:"config"`
			}
			if data.Len() > 0 && json.Unmarshal(data.Bytes(), &manifest) == nil {
				var children []string
				for _, item := range manifest.Manifests {
					children = append(children, item.Digest)
				}
				for _, item := range manifest.Layers {
					children = append(children, item.Digest)
				}
				if manifest.Config.Digest != "" {
					children = append(children, manifest.Config.Digest)
				}
				metadata["sha256:"+actual] = children
			}
		}
	}
	// Drain gzip to check its checksum, including the trailer.
	if _, err := io.Copy(io.Discard, gz); err != nil {
		return err
	}
	var index struct {
		SchemaVersion int `json:"schemaVersion"`
		Manifests     []struct {
			Digest string `json:"digest"`
		} `json:"manifests"`
	}
	if len(idx) == 0 || json.NewDecoder(bytes.NewReader(idx)).Decode(&index) != nil || index.SchemaVersion != 2 || len(index.Manifests) == 0 {
		return fmt.Errorf("离线包缺少有效的 images/index.json")
	}
	var pending []string
	for _, m := range index.Manifests {
		pending = append(pending, m.Digest)
	}
	seen := map[string]bool{}
	for len(pending) > 0 {
		digest := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[digest] {
			continue
		}
		seen[digest] = true
		if !blobs[digest] {
			return fmt.Errorf("OCI 镜像材料缺失: %s", digest)
		}
		pending = append(pending, metadata[digest]...)
	}
	return nil
}
