/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/

package storage

import (
	"fmt"
	"regexp"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"k8s.io/apimachinery/pkg/util/validation"
)

// Only explicitly named whole disks or stable disk symlinks may be declared.
var cephDevicePath = regexp.MustCompile(`^/dev/((sd|vd|xvd|hd)[a-z]+|nvme[0-9]+n[0-9]+|mmcblk[0-9]+|disk/by-(id|path)/[a-zA-Z0-9_.:+-]+)$`)

// validateCephConfig is intentionally independent of node access. Device
// identity, mount state and signatures still require a remote read-only check.
func validateCephConfig(cfg api.CephCfg, nodes map[string]bool) error {
	if len(cfg.Nodes) == 0 {
		return fmt.Errorf("Ceph requires explicitly declared storage nodes and devices")
	}
	if cfg.ReplicaSize < 0 || cfg.ReplicaSize > len(cfg.Nodes) {
		return fmt.Errorf("Ceph replicaSize must be positive and no greater than the number of storage nodes; omit it for the default")
	}
	seenNodes := map[string]bool{}
	for _, node := range cfg.Nodes {
		if len(validation.IsDNS1123Subdomain(node.Name)) != 0 || !nodes[node.Name] || seenNodes[node.Name] {
			return fmt.Errorf("Ceph storage node %q is unknown or duplicated", node.Name)
		}
		seenNodes[node.Name] = true
		if len(node.Devices) == 0 {
			return fmt.Errorf("Ceph node %q requires explicitly declared devices", node.Name)
		}
		seenDevices := map[string]bool{}
		for _, device := range node.Devices {
			if !cephDevicePath.MatchString(device) || seenDevices[device] {
				return fmt.Errorf("Ceph device %q on node %q is invalid or duplicated", device, node.Name)
			}
			seenDevices[device] = true
		}
	}
	return nil
}
