/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/

package storage

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

type cephDiskInfo struct {
	Type        string          `json:"type"`
	Filesystem  json.RawMessage `json:"fstype"`
	Mountpoints json.RawMessage `json:"mountpoints"`
	Children    []cephDiskInfo  `json:"children"`
}

// checkCephDiskInfo fails closed when a disk has partitions, holders, a
// filesystem or any active mount. It never declares an uninspectable disk safe.
func checkCephDiskInfo(raw []byte) error {
	var result struct {
		Devices []cephDiskInfo `json:"blockdevices"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return fmt.Errorf("parse lsblk output: %w", err)
	}
	if len(result.Devices) != 1 || result.Devices[0].Type != "disk" {
		return fmt.Errorf("expected exactly one whole disk")
	}
	disk := result.Devices[0]
	if len(disk.Filesystem) == 0 || len(disk.Mountpoints) == 0 {
		return fmt.Errorf("lsblk did not report filesystem and mount points")
	}
	var filesystem *string
	var mounts []*string
	if err := json.Unmarshal(disk.Filesystem, &filesystem); err != nil {
		return fmt.Errorf("parse disk filesystem: %w", err)
	}
	if err := json.Unmarshal(disk.Mountpoints, &mounts); err != nil || mounts == nil {
		return fmt.Errorf("parse disk mount points")
	}
	if len(disk.Children) != 0 || (filesystem != nil && *filesystem != "") {
		return fmt.Errorf("disk has partitions, holders, a filesystem or a mount")
	}
	for _, mount := range mounts {
		if mount != nil && *mount != "" {
			return fmt.Errorf("disk has partitions, holders, a filesystem or a mount")
		}
	}
	return nil
}

func checkCephSignatures(raw []byte) error {
	var result struct {
		Signatures []json.RawMessage `json:"signatures"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return fmt.Errorf("parse wipefs output: %w", err)
	}
	if result.Signatures == nil {
		return fmt.Errorf("wipefs did not return a signatures list")
	}
	if len(result.Signatures) != 0 {
		return fmt.Errorf("disk has existing signatures")
	}
	return nil
}

// blueStoreFSID reads the Ceph cluster identity from a BlueStore label.
func blueStoreFSID(label []byte) (string, bool, error) {
	if !strings.HasPrefix(string(label), "bluestore block device\n") {
		return "", false, nil
	}
	if len(label) < 98 || label[60] < 2 || label[61] > 2 {
		return "", true, fmt.Errorf("cannot identify BlueStore metadata")
	}
	limit := 66 + int(binary.LittleEndian.Uint32(label[62:66]))
	if limit > len(label) || limit < 98 {
		return "", true, fmt.Errorf("invalid BlueStore metadata")
	}
	pos := 98
	readString := func() (string, error) {
		if pos+4 > limit {
			return "", fmt.Errorf("invalid BlueStore metadata")
		}
		n := int(binary.LittleEndian.Uint32(label[pos : pos+4]))
		pos += 4
		if n > limit-pos {
			return "", fmt.Errorf("invalid BlueStore metadata")
		}
		value := string(label[pos : pos+n])
		pos += n
		return value, nil
	}
	if _, err := readString(); err != nil {
		return "", true, err
	}
	if pos+4 > limit {
		return "", true, fmt.Errorf("invalid BlueStore metadata")
	}
	count := binary.LittleEndian.Uint32(label[pos : pos+4])
	pos += 4
	if uint64(count) > uint64(limit-pos)/8 {
		return "", true, fmt.Errorf("invalid BlueStore metadata")
	}
	for i := uint32(0); i < count; i++ {
		key, err := readString()
		if err != nil {
			return "", true, err
		}
		value, err := readString()
		if err != nil {
			return "", true, err
		}
		if key == "ceph_fsid" {
			return strings.ToLower(value), true, nil
		}
	}
	return "", true, fmt.Errorf("BlueStore label has no cluster FSID")
}

func inspectCephLabels(runtime connector.Runtime, device, expected string) (bool, error) {
	out, err := runtime.GetRunner().SudoCmd("lsblk -bdnro SIZE "+device, false)
	if err != nil {
		return false, err
	}
	size, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil {
		return false, fmt.Errorf("read disk size: %w", err)
	}
	found := false
	for _, offset := range []int64{0, 1073741824, 10737418240, 107374182400, 1073741824000} {
		if offset+23 > size {
			continue
		}
		cmd := fmt.Sprintf("dd if=%s iflag=skip_bytes,count_bytes skip=%d count=4096 status=none | base64 -w0", device, offset)
		out, err := runtime.GetRunner().SudoCmd("set -o pipefail; "+cmd, false)
		if err != nil {
			return false, fmt.Errorf("read BlueStore label at %d: %w", offset, err)
		}
		label, err := base64.StdEncoding.DecodeString(strings.TrimSpace(out))
		if err != nil {
			return false, err
		}
		fsid, present, err := blueStoreFSID(label)
		if err != nil {
			return false, err
		}
		if present {
			if expected == "" || fsid != expected {
				return false, fmt.Errorf("BlueStore label belongs to Ceph cluster %s; expected %s", fsid, expected)
			}
			found = true
		}
	}
	return found, nil
}

type checkCephDisks struct{ common.KubeAction }

func (a *checkCephDisks) Execute(runtime connector.Runtime) error {
	var devices []string
	for _, node := range a.KubeConf.Cluster.Storage.Ceph.Nodes {
		if node.Name == runtime.RemoteHost().GetName() {
			devices = node.Devices
			break
		}
	}
	expectedFSID, _ := a.ModuleCache.GetMustString(cephStorageFSID)
	seen := map[string]bool{}
	for _, device := range devices {
		if !cephDevicePath.MatchString(device) {
			return fmt.Errorf("invalid Ceph device %q", device)
		}
		resolved, err := runtime.GetRunner().SudoCmd("readlink -e "+device, false)
		if err != nil {
			return fmt.Errorf("resolve Ceph device %s: %w", device, err)
		}
		resolved = strings.TrimSpace(resolved)
		if !cephDevicePath.MatchString(resolved) || seen[resolved] {
			return fmt.Errorf("Ceph device %s resolves to an invalid or duplicate disk %q", device, resolved)
		}
		seen[resolved] = true
		owned, err := inspectCephLabels(runtime, resolved, expectedFSID)
		if err != nil {
			return fmt.Errorf("Ceph disk %s: %w", device, err)
		}
		if owned {
			continue
		}
		info, err := runtime.GetRunner().SudoCmd("lsblk --json --output NAME,TYPE,FSTYPE,MOUNTPOINTS "+resolved, false)
		if err != nil {
			return fmt.Errorf("inspect Ceph disk %s: %w", device, err)
		}
		if err := checkCephDiskInfo([]byte(info)); err != nil {
			return fmt.Errorf("Ceph disk %s: %w", device, err)
		}
		signatures, err := runtime.GetRunner().SudoCmd("wipefs --json --no-act "+resolved, false)
		if err != nil {
			return fmt.Errorf("inspect Ceph disk %s signatures: %w", device, err)
		}
		if err := checkCephSignatures([]byte(signatures)); err != nil {
			return fmt.Errorf("Ceph disk %s: %w", device, err)
		}
	}
	return nil
}
