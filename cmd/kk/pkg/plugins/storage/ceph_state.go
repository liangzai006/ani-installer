/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/

package storage

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

const cephStorageFSID = "cephStorageFSID"

var cephFSIDPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

type existingCephCluster struct {
	Spec struct {
		Storage struct {
			UseAllNodes   bool `json:"useAllNodes"`
			UseAllDevices bool `json:"useAllDevices"`
			Nodes         []struct {
				Name    string `json:"name"`
				Devices []struct {
					Name string `json:"name"`
				} `json:"devices"`
			} `json:"nodes"`
		} `json:"storage"`
	} `json:"spec"`
	Status struct {
		Ceph struct {
			FSID string `json:"fsid"`
		} `json:"ceph"`
	} `json:"status"`
}

func matchingCephFSID(raw []byte, cfg api.CephCfg) (string, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return "", nil
	}
	var cluster existingCephCluster
	if err := json.Unmarshal(raw, &cluster); err != nil {
		return "", fmt.Errorf("parse existing Ceph cluster: %w", err)
	}
	storage := cluster.Spec.Storage
	if storage.UseAllNodes || storage.UseAllDevices || len(storage.Nodes) != len(cfg.Nodes) || !cephFSIDPattern.MatchString(cluster.Status.Ceph.FSID) {
		return "", nil
	}
	requested := make(map[string]map[string]bool, len(cfg.Nodes))
	for _, node := range cfg.Nodes {
		devices := make(map[string]bool, len(node.Devices))
		for _, device := range node.Devices {
			devices[device] = true
		}
		requested[node.Name] = devices
	}
	seen := make(map[string]bool, len(storage.Nodes))
	for _, node := range storage.Nodes {
		devices, ok := requested[node.Name]
		if !ok || seen[node.Name] || len(devices) != len(node.Devices) {
			return "", nil
		}
		seen[node.Name] = true
		for _, device := range node.Devices {
			if !devices[device.Name] {
				return "", nil
			}
			delete(devices, device.Name)
		}
	}
	return strings.ToLower(cluster.Status.Ceph.FSID), nil
}

type readCephStorageState struct{ common.KubeAction }

func (a *readCephStorageState) Execute(runtime connector.Runtime) error {
	cmd := "if [ -x /usr/local/bin/kubectl ] && [ -f /etc/kubernetes/admin.conf ]; then /usr/local/bin/kubectl --kubeconfig=/etc/kubernetes/admin.conf --request-timeout=15s -n rook-ceph get cephcluster rook-ceph --ignore-not-found -o json 2>/dev/null || true; fi"
	out, err := runtime.GetRunner().SudoCmd(cmd, false)
	if err != nil {
		return err
	}
	fsid, err := matchingCephFSID([]byte(out), a.KubeConf.Cluster.Storage.Ceph)
	if err != nil {
		return err
	}
	a.ModuleCache.Set(cephStorageFSID, fsid)
	return nil
}
