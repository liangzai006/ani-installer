/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package container

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"k8s.io/apimachinery/pkg/util/validation"
)

const registryTrustDir = "/etc/containerd/certs.d"
const registryTrustConfig = "/etc/containerd/config.toml"
const registryInfoCommand = "timeout 20s crictl --runtime-endpoint unix:///run/containerd/containerd.sock info"

// RegistryTrustOrigin accepts only a single HTTPS registry authority, suitable
// for a scoped containerd directory as well as an image registry name.
func RegistryTrustOrigin(address string) (string, string, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || (u.Path != "" && u.Path != "/") {
		return "", "", fmt.Errorf("registryTrust url must be an HTTPS origin")
	}
	hostname := strings.ToLower(u.Hostname())
	if net.ParseIP(hostname) == nil && len(validation.IsDNS1123Subdomain(hostname)) != 0 {
		return "", "", fmt.Errorf("invalid registryTrust hostname")
	}
	if u.Port() != "" {
		port, err := strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return "", "", fmt.Errorf("invalid registryTrust port")
		}
	}
	if strings.HasSuffix(u.Host, ":") {
		return "", "", fmt.Errorf("empty registryTrust port")
	}
	u.Host, u.Path = strings.ToLower(u.Host), ""
	return u.String(), u.Host, nil
}

// RegistryTrustPlan retains a private copy of the original config for a guarded
// rollback. Never log or serialize the plan: unrelated registry auth may exist.
type RegistryTrustPlan struct {
	Origin, Host, Owner, CA, CAPath, HostsPath, OwnerPath string
	OriginalConfig, Config, HostsConfig                   string
	ExistingOwner, ExistingCA, ExistingHosts              string
	HostsMode, Restart                                    bool
}

func PlanRegistryTrust(original, address, owner, ca string) (*RegistryTrustPlan, error) {
	origin, host, err := RegistryTrustOrigin(address)
	if err != nil {
		return nil, err
	}
	var config map[string]interface{}
	if _, err := toml.Decode(original, &config); err != nil {
		return nil, fmt.Errorf("invalid containerd TOML configuration")
	}
	if config["version"] != int64(2) {
		return nil, fmt.Errorf("registryTrust requires containerd 1.x config version 2")
	}
	if imports, ok := config["imports"]; ok {
		entries, ok := imports.([]interface{})
		if !ok || len(entries) != 0 {
			return nil, fmt.Errorf("registryTrust does not manage imported containerd configurations")
		}
	}
	plugins, ok := config["plugins"].(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("missing containerd CRI plugin configuration")
	}
	cri, ok := plugins["io.containerd.grpc.v1.cri"].(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("missing containerd 1.x CRI plugin configuration")
	}
	registry, err := trustTable(cri, "registry")
	if err != nil {
		return nil, err
	}
	p := &RegistryTrustPlan{Origin: origin, Host: host, Owner: fmt.Sprintf("%s\n%s\nsha256:%x\n", owner, origin, sha256.Sum256([]byte(ca))), CA: ca, OriginalConfig: original, Config: original}
	dir := filepath.Join(registryTrustDir, host)
	p.CAPath, p.HostsPath, p.OwnerPath = filepath.Join(dir, "ca.crt"), filepath.Join(dir, "hosts.toml"), filepath.Join(dir, ".kubekey-trust")
	// Both clients with --hosts-dir and nodes already using config_path can
	// consume the same scoped file. No credentials or insecure fallback.
	p.HostsConfig = fmt.Sprintf("# Managed by ANI Installer registryTrust\nserver = %q\n[host.%q]\n  capabilities = [\"pull\", \"resolve\"]\n  ca = %q\n  skip_verify = false\n", origin, origin, p.CAPath)
	configPath, validPath := registry["config_path"].(string)
	if registry["config_path"] != nil && !validPath {
		return nil, fmt.Errorf("invalid containerd registry config_path")
	}
	if configPath != "" {
		if configPath != registryTrustDir {
			return nil, fmt.Errorf("registryTrust supports config_path %s only", registryTrustDir)
		}
		// containerd rejects this combination. Do not silently migrate the
		// bootstrap registry, mirrors, or unrelated TLS settings.
		if mirrors, ok := registry["mirrors"].(map[string]interface{}); ok && len(mirrors) != 0 {
			return nil, fmt.Errorf("containerd config_path conflicts with legacy mirrors")
		}
		if configs, ok := registry["configs"].(map[string]interface{}); ok {
			for _, entry := range configs {
				if table, ok := entry.(map[string]interface{}); ok && table["tls"] != nil {
					return nil, fmt.Errorf("containerd config_path conflicts with legacy TLS configuration")
				}
			}
		}
		p.HostsMode = true
		return p, nil
	}
	if mirrors, ok := registry["mirrors"].(map[string]interface{}); ok {
		if _, exists := mirrors[host]; exists {
			return nil, fmt.Errorf("registryTrust target already has a legacy registry mirror")
		}
	}
	configs, err := trustTable(registry, "configs")
	if err != nil {
		return nil, err
	}
	entry, err := trustTable(configs, host)
	if err != nil {
		return nil, err
	}
	tls, err := trustTable(entry, "tls")
	if err != nil {
		return nil, err
	}
	for key, value := range tls {
		switch key {
		case "ca_file":
			if value != "" && value != p.CAPath {
				return nil, fmt.Errorf("registryTrust target already uses another CA file")
			}
		case "insecure_skip_verify":
			if value != false {
				return nil, fmt.Errorf("registryTrust target already disables TLS verification")
			}
		default:
			if value != "" {
				return nil, fmt.Errorf("registryTrust target has unsupported TLS settings")
			}
		}
	}
	if tls["ca_file"] == p.CAPath && tls["insecure_skip_verify"] == false {
		return p, nil
	}
	tls["ca_file"], tls["insecure_skip_verify"] = p.CAPath, false
	var output bytes.Buffer
	if err := toml.NewEncoder(&output).Encode(config); err != nil {
		return nil, fmt.Errorf("encode containerd registry trust configuration")
	}
	p.Config, p.Restart = output.String(), true
	return p, nil
}

func trustTable(parent map[string]interface{}, key string) (map[string]interface{}, error) {
	if parent[key] == nil {
		parent[key] = map[string]interface{}{}
	}
	table, ok := parent[key].(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("containerd registry configuration contains a non-table value")
	}
	return table, nil
}

func CheckRegistryTrustFiles(p *RegistryTrustPlan, owner, ca, hosts string) error {
	if owner != "" && owner != p.Owner {
		return fmt.Errorf("registryTrust directory belongs to another installation")
	}
	if owner == "" && (ca != "" || hosts != "") {
		return fmt.Errorf("registryTrust refuses existing unmanaged CA or hosts.toml")
	}
	if ca != "" && strings.TrimSpace(ca) != strings.TrimSpace(p.CA) {
		return fmt.Errorf("registryTrust CA changed; explicit CA rotation is required")
	}
	if hosts != "" && hosts != p.HostsConfig {
		return fmt.Errorf("registryTrust hosts.toml differs from the managed configuration")
	}
	p.ExistingOwner, p.ExistingCA, p.ExistingHosts = owner, ca, hosts
	return nil
}

// Read/write containerd config without Runner's debug stdout logging because it
// may include pre-existing registry passwords. Errors never include its content.
func trustExec(r *connector.Runner, command string) (string, error) {
	if r == nil || r.Conn == nil {
		return "", fmt.Errorf("registryTrust requires a node connection")
	}
	out, code, err := r.Conn.Exec(trustSudo(command), r.Host)
	if err != nil || code != 0 {
		return "", fmt.Errorf("registryTrust node command failed (exit %d)", code)
	}
	return out, nil
}

func trustQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }

func trustSudo(command string) string { return "sudo -E /bin/bash -c " + trustQuote(command) }

func readTrustFile(r *connector.Runner, path string) (string, error) {
	q := trustQuote(path)
	// The native SSH Exec trims whitespace. Use its existing base64 file
	// transfer convention so ownership markers and config hashes retain bytes.
	out, err := trustExec(r, "test ! -L "+q+" && if test -e "+q+"; then test -f "+q+" && test -s "+q+" && base64 -w 0 "+q+"; fi")
	if err != nil {
		return "", err
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(out))
	if err != nil {
		return "", fmt.Errorf("decode registryTrust node file")
	}
	return string(data), nil
}

func InspectRegistryTrust(r *connector.Runner, address, owner, ca string) (*RegistryTrustPlan, error) {
	original, err := readTrustFile(r, registryTrustConfig)
	if err != nil {
		return nil, err
	}
	p, err := PlanRegistryTrust(original, address, owner, ca)
	if err != nil {
		return nil, err
	}
	for _, dir := range []string{"/etc/containerd", registryTrustDir, filepath.Dir(p.CAPath)} {
		if _, err := trustExec(r, "test ! -L "+trustQuote(dir)); err != nil {
			return nil, fmt.Errorf("registryTrust requires real containerd directories")
		}
	}
	state, err := readTrustFile(r, p.OwnerPath)
	if err != nil {
		return nil, err
	}
	cert, err := readTrustFile(r, p.CAPath)
	if err != nil {
		return nil, err
	}
	hosts, err := readTrustFile(r, p.HostsPath)
	if err != nil {
		return nil, err
	}
	if err := CheckRegistryTrustFiles(p, state, cert, hosts); err != nil {
		return nil, err
	}
	info, err := trustExec(r, registryInfoCommand)
	if err != nil {
		return nil, fmt.Errorf("read active containerd CRI registry configuration")
	}
	active, err := activeTrustRegistry(info)
	if err != nil {
		return nil, err
	}
	if active.ConfigPath != "" && !p.HostsMode || p.HostsMode && active.ConfigPath != registryTrustDir {
		return nil, fmt.Errorf("running containerd config_path differs from the supported disk configuration")
	}
	if !p.HostsMode && !active.matches(p) {
		p.Restart = true
	}
	// Validate node DNS, reachability and server identity with a temporary public
	// CA before changing registry files or restarting any node's daemon.
	if err := probeTrustRegistry(r, p, true); err != nil {
		return nil, err
	}
	return p, nil
}

type activeTrustConfig struct {
	ConfigPath string `json:"configPath"`
	Configs    map[string]struct {
		TLS struct {
			CAFile     string `json:"caFile"`
			CertFile   string `json:"certFile"`
			KeyFile    string `json:"keyFile"`
			SkipVerify bool   `json:"insecure_skip_verify"`
		} `json:"tls"`
	} `json:"configs"`
}

func activeTrustRegistry(info string) (*activeTrustConfig, error) {
	var result struct {
		Config *struct {
			Registry *activeTrustConfig `json:"registry"`
		} `json:"config"`
	}
	if json.Unmarshal([]byte(info), &result) != nil || result.Config == nil || result.Config.Registry == nil {
		return nil, fmt.Errorf("missing active containerd CRI registry configuration")
	}
	return result.Config.Registry, nil
}

func (active *activeTrustConfig) matches(p *RegistryTrustPlan) bool {
	if p.HostsMode {
		return active.ConfigPath == registryTrustDir
	}
	tls := active.Configs[p.Host].TLS
	return active.ConfigPath == "" && tls.CAFile == p.CAPath && !tls.SkipVerify && tls.CertFile == "" && tls.KeyFile == ""
}

// Install using same-directory rename and a hash of the preflight snapshot.
// The short file operation has no data in command arguments or temporary files
// outside the private SCP staging directory; file contents are not logged.
func trustWriteCommand(path, previous, next, mode, payload string) string {
	q := trustQuote(path)
	guard := "test ! -e " + q
	if previous != "" {
		guard = "test -f " + q + " && test \"$(sha256sum " + q + " | cut -d ' ' -f 1)\" = " + trustQuote(fmt.Sprintf("%x", sha256.Sum256([]byte(previous))))
	}
	commit := "mv -f \"$kk_registry_tmp\" " + q
	if previous == "" {
		// A new file is reserved atomically: never overwrite a concurrent owner.
		commit = "ln \"$kk_registry_tmp\" " + q
	}
	return "set -eu\n" +
		"test ! -L " + q + "\n" + guard + "\n" +
		"kk_registry_tmp=$(mktemp " + trustQuote(path+".kk.XXXXXXXXXX") + ")\n" +
		"trap 'rm -f \"$kk_registry_tmp\"' EXIT\n" +
		"chmod " + mode + " \"$kk_registry_tmp\"\ncat " + trustQuote(payload) + " > \"$kk_registry_tmp\"\n" +
		"test \"$(sha256sum \"$kk_registry_tmp\" | cut -d ' ' -f 1)\" = " + trustQuote(fmt.Sprintf("%x", sha256.Sum256([]byte(next)))) + "\n" +
		"test ! -L " + q + "\n" + guard + "\n" +
		commit + "\n"
}

func writeTrustFile(r *connector.Runner, path, previous, next, mode string) error {
	if previous == next {
		current, err := readTrustFile(r, path)
		if err != nil || current != previous {
			return fmt.Errorf("registryTrust file %s changed after preflight", path)
		}
		return nil
	}
	return withTrustPayload(r, next, func(payload string) error {
		if _, err := trustExec(r, trustWriteCommand(path, previous, next, mode, payload)); err != nil {
			return fmt.Errorf("write registryTrust file %s failed; file changed concurrently or node write failed", path)
		}
		return nil
	})
}

func ApplyRegistryTrust(r *connector.Runner, p *RegistryTrustPlan) error {
	if _, err := trustExec(r, "mkdir -p "+trustQuote(filepath.Dir(p.CAPath))); err != nil {
		return err
	}
	// Reserve ownership first so an interrupted first install can be retried.
	for _, file := range []struct{ path, old, next string }{
		{p.OwnerPath, p.ExistingOwner, p.Owner}, {p.CAPath, p.ExistingCA, p.CA}, {p.HostsPath, p.ExistingHosts, p.HostsConfig},
	} {
		if err := writeTrustFile(r, file.path, file.old, file.next, "644"); err != nil {
			return err
		}
	}
	if err := writeTrustFile(r, registryTrustConfig, p.OriginalConfig, p.Config, "600"); err != nil {
		return err
	}
	if p.Restart {
		_, err := trustExec(r, "timeout 30s containerd --config /etc/containerd/config.toml config dump >/dev/null && timeout 60s systemctl restart containerd")
		if err != nil {
			return rollbackRegistryTrust(r, p, "activate registryTrust failed")
		}
	}
	var verified bool
	for attempt := 0; attempt < 10; attempt++ {
		info, err := trustExec(r, registryInfoCommand)
		if err == nil {
			if active, err := activeTrustRegistry(info); err == nil && active.matches(p) {
				verified = true
				break
			}
		}
		time.Sleep(time.Second)
	}
	if !verified {
		return rollbackRegistryTrust(r, p, "running containerd did not load the registryTrust configuration")
	}
	return probeTrustRegistry(r, p, false)
}

func probeTrustRegistry(r *connector.Runner, p *RegistryTrustPlan, preflight bool) error {
	probe := func(caPath string) error {
		command := "curl --proto '=https' --noproxy '*' --connect-timeout 5 --max-time 20 -sS -o /dev/null -w '%{http_code}' --cacert " + trustQuote(caPath) + " " + trustQuote(p.Origin+"/v2/")
		status, err := trustExec(r, command)
		if err != nil || (strings.TrimSpace(status) != "200" && strings.TrimSpace(status) != "401") {
			return fmt.Errorf("registryTrust node HTTPS /v2/ verification failed")
		}
		return nil
	}
	if preflight {
		return withTrustPayload(r, p.CA, probe)
	}
	return probe(p.CAPath)
}

var trustTempDirectory = regexp.MustCompile(`^/tmp/kk-registry-trust\.[a-zA-Z0-9]{10}$`)

// Use the native SCP interface. Local files are 0600 and the remote directory
// is 0700; both are removed on every normal success/error path.
func withTrustPayload(r *connector.Runner, payload string, use func(string) error) (result error) {
	local, err := os.CreateTemp("", "kk-registry-trust-")
	if err != nil {
		return fmt.Errorf("create private registryTrust staging file: %w", err)
	}
	defer func() {
		if err := os.Remove(local.Name()); err != nil {
			result = trustCleanupError(result, "remove local registryTrust staging file")
		}
	}()
	if _, err := local.WriteString(payload); err != nil {
		_ = local.Close()
		return fmt.Errorf("write private registryTrust staging file")
	}
	if err := local.Close(); err != nil {
		return fmt.Errorf("close registryTrust staging file")
	}
	out, code, err := r.Conn.Exec("umask 077; mktemp -d /tmp/kk-registry-trust.XXXXXXXXXX", r.Host)
	if err != nil || code != 0 {
		return fmt.Errorf("create private node registryTrust staging directory")
	}
	dir := strings.TrimSpace(out)
	if !trustTempDirectory.MatchString(dir) {
		return fmt.Errorf("invalid node registryTrust staging directory")
	}
	remote := filepath.Join(dir, "payload")
	defer func() {
		_, code, err := r.Conn.Exec("rm -f -- "+trustQuote(remote)+" && rmdir -- "+trustQuote(dir), r.Host)
		if err != nil || code != 0 {
			result = trustCleanupError(result, "clean node registryTrust staging directory failed")
		}
	}()
	if err := r.Conn.Scp(local.Name(), remote, r.Host); err != nil {
		return fmt.Errorf("copy private registryTrust staging file")
	}
	return use(remote)
}

func trustCleanupError(result error, message string) error {
	if result == nil {
		return fmt.Errorf("%s", message)
	}
	return fmt.Errorf("%v; %s", result, message)
}

// RemoveHarborProbeImage removes only this check's unique image reference. It
// never prunes shared content, other image names, or the bootstrap source image.
func RemoveHarborProbeImage(r *connector.Runner, image string) error {
	pattern := regexp.MustCompile(`^(?:[a-z0-9.-]+|\[[0-9a-f:]+\])(?::[0-9]+)?/[a-z0-9][a-z0-9-]*/kk-check-[a-f0-9]{24}@sha256:[a-f0-9]{64}$`)
	if !pattern.MatchString(image) {
		return fmt.Errorf("invalid Harbor probe image reference for cleanup")
	}
	out, err := trustExec(r, "timeout 20s ctr -n k8s.io images ls -q")
	if err != nil {
		return fmt.Errorf("list node images for Harbor probe cleanup")
	}
	for _, ref := range strings.Fields(out) {
		if ref == image {
			if _, err := trustExec(r, "timeout 20s ctr -n k8s.io images rm "+trustQuote(image)); err != nil {
				return fmt.Errorf("remove exact Harbor probe image reference")
			}
			break
		}
	}
	return nil
}

func rollbackRegistryTrust(r *connector.Runner, p *RegistryTrustPlan, reason string) error {
	if p.Config == p.OriginalConfig {
		return fmt.Errorf("%s; containerd configuration was not rewritten in this run", reason)
	}
	if err := writeTrustFile(r, registryTrustConfig, p.Config, p.OriginalConfig, "600"); err != nil {
		return fmt.Errorf("%s; guarded containerd rollback also failed", reason)
	}
	if _, err := trustExec(r, "timeout 60s systemctl restart containerd"); err != nil {
		return fmt.Errorf("%s; original config restored but containerd restart failed", reason)
	}
	return fmt.Errorf("%s; original containerd configuration restored", reason)
}
