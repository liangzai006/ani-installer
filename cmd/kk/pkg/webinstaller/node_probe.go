package webinstaller

import (
	"context"
	"fmt"
	"net/http"
	"time"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
)

func (s *Server) probeHosts(list func(http.ResponseWriter, context.Context, []api.HostCfg, []api.HostCfg)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Hosts []api.HostCfg `json:"hosts"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, 400, "invalid_config")
			return
		}
		s.probeMu.Lock()
		defer s.probeMu.Unlock()
		if r.Context().Err() != nil {
			return
		}
		lock, err := AcquireWorkLock(s.opts.WorkDir)
		if err != nil {
			writeError(w, 409, "workdir_locked")
			return
		}
		defer lock.Close()
		hosts := api.SetDefaultHostsCfg(&api.ClusterSpec{Hosts: req.Hosts})
		// A restored draft has masked credentials. Reuse them only for the saved SSH target.
		var saved []api.HostCfg
		for _, h := range hosts {
			if h.Password == maskedValue || h.PrivateKey == maskedValue {
				d, err := readDraft(s.opts.WorkDir)
				if err == nil {
					cfg, err := ParseConfig([]byte(d.YAML))
					if err == nil {
						saved = api.SetDefaultHostsCfg(&cfg.Cluster.Spec)
					}
				}
				break
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		list(w, ctx, hosts, saved)
	}
}

func probeNodeCommand(ctx context.Context, host api.HostCfg, saved []api.HostCfg, command string) (string, error) {
	if host.Password == maskedValue || host.PrivateKey == maskedValue {
		var match *api.HostCfg
		matches := 0
		for i := range saved {
			h := &saved[i]
			if h.Address != host.Address || h.Port != host.Port || h.User != host.User {
				continue
			}
			match = h
			matches++
			if h.Name == host.Name {
				matches = 1
				break
			}
		}
		if matches == 1 {
			if host.Password == maskedValue {
				host.Password = match.Password
			}
			if host.PrivateKey == maskedValue {
				host.PrivateKey = match.PrivateKey
			}
		}
		if host.Password == maskedValue || host.PrivateKey == maskedValue {
			return "", fmt.Errorf("node_credentials_required")
		}
	}
	timeout := min(*host.Timeout, int64(15))
	host.Timeout = &timeout
	runner, closeProbe, err := connectProbe(ctx, host)
	if err != nil {
		return "", fmt.Errorf("node_ssh_failed")
	}
	defer closeProbe()
	return runner.Cmd(command, false)
}
