package webui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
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

func (s *Server) probeStorageDisks(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Hosts []probeHost `json:"hosts"`
	}
	if !decode(w, r, &body) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	nodes := make([]probeDisksNode, len(body.Hosts))
	var wg sync.WaitGroup
	for i, host := range body.Hosts {
		wg.Add(1)
		go func(i int, host probeHost) {
			defer wg.Done()
			node := probeDisksNode{Node: host.Name, Address: host.Address, Disks: []hostDisk{}}
			if strings.TrimSpace(host.Address) == "" {
				node.Error = "请先填写节点地址"
			} else {
				output, err := probeHostCommandSSH(ctx, host, probeDisksCommand, "磁盘")
				if err == nil {
					node.Disks, err = parseDisksOutput(output)
				}
				if err != nil {
					node.Error = err.Error()
				}
			}
			nodes[i] = node
		}(i, host)
	}
	wg.Wait()
	sendJSON(w, http.StatusOK, map[string]interface{}{"nodes": nodes})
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
