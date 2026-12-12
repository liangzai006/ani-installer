package webinstaller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
)

type hostDisk struct {
	Name        string `json:"name"`
	Size        uint64 `json:"size"`
	Model       string `json:"model"`
	Unavailable string `json:"unavailable,omitempty"`
}

type probeDisksNode struct {
	Node    string     `json:"node"`
	Address string     `json:"address"`
	Disks   []hostDisk `json:"disks"`
	Error   string     `json:"error,omitempty"`
}

const probeDisksCommand = "lsblk --json --bytes --paths --output NAME,SIZE,TYPE,FSTYPE,MOUNTPOINTS,RO,MODEL"

func storageDisks(w http.ResponseWriter, ctx context.Context, hosts, saved []api.HostCfg) {
	nodes := make([]probeDisksNode, len(hosts))
	var wg sync.WaitGroup
	for i, host := range hosts {
		wg.Add(1)
		go func(i int, host api.HostCfg) {
			defer wg.Done()
			nodes[i] = readNodeDisks(ctx, host, saved)
		}(i, host)
	}
	wg.Wait()
	writeJSON(w, 200, map[string]any{"nodes": nodes})
}

func readNodeDisks(ctx context.Context, host api.HostCfg, saved []api.HostCfg) probeDisksNode {
	node := probeDisksNode{Node: host.Name, Address: host.Address, Disks: []hostDisk{}}
	out, err := probeNodeCommand(ctx, host, saved, probeDisksCommand)
	if err != nil {
		node.Error = "读取磁盘失败，请检查 SSH 凭据和节点上的 lsblk"
		return node
	}
	node.Disks, err = parseDisksOutput(out)
	if err != nil {
		node.Error = "无法解析 lsblk 返回的磁盘信息"
	}
	return node
}

func parseDisksOutput(output string) ([]hostDisk, error) {
	var result struct {
		Devices []struct {
			Name        string            `json:"name"`
			Size        uint64            `json:"size"`
			Type        string            `json:"type"`
			Filesystem  string            `json:"fstype"`
			Mountpoints []string          `json:"mountpoints"`
			ReadOnly    bool              `json:"ro"`
			Model       string            `json:"model"`
			Children    []json.RawMessage `json:"children"`
		} `json:"blockdevices"`
	}
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		return nil, fmt.Errorf("解析磁盘信息失败：%w", err)
	}
	disks := []hostDisk{}
	for _, device := range result.Devices {
		if device.Type != "disk" {
			continue
		}
		disk := hostDisk{Name: device.Name, Size: device.Size, Model: strings.TrimSpace(device.Model)}
		switch {
		case device.ReadOnly:
			disk.Unavailable = "只读磁盘"
		case len(device.Children) > 0:
			disk.Unavailable = "已有分区或子设备"
		case device.Filesystem != "":
			disk.Unavailable = "已有文件系统：" + device.Filesystem
		default:
			for _, mountpoint := range device.Mountpoints {
				if mountpoint != "" {
					disk.Unavailable = "已挂载：" + mountpoint
					break
				}
			}
		}
		disks = append(disks, disk)
	}
	return disks, nil
}
