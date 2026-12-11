/*
 Copyright 2022 The KubeSphere Authors.

 Licensed under the Apache License, Version 2.0 (the "License");
 you may not use this file except in compliance with the License.
 You may obtain a copy of the License at

     http://www.apache.org/licenses/LICENSE-2.0

 Unless required by applicable law or agreed to in writing, software
 distributed under the License is distributed on an "AS IS" BASIS,
 WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 See the License for the specific language governing permissions and
 limitations under the License.
*/

package v1alpha2

type StorageConfig struct {
	OpenEBS OpenEBSCfg `yaml:"openebs" json:"openebs,omitempty"`
	Ceph    CephCfg    `yaml:"ceph" json:"ceph,omitempty"`
}

type OpenEBSCfg struct {
	BasePath string `yaml:"basePath" json:"basePath,omitempty"`
}

// CephCfg declares the nodes and devices Rook may use for Ceph.
type CephCfg struct {
	ReplicaSize             int               `yaml:"replicaSize" json:"replicaSize,omitempty"`
	MakeDefaultStorageClass bool              `yaml:"makeDefaultStorageClass" json:"makeDefaultStorageClass,omitempty"`
	Nodes                   []CephStorageNode `yaml:"nodes" json:"nodes,omitempty"`
}

type CephStorageNode struct {
	Name    string   `yaml:"name" json:"name,omitempty"`
	Devices []string `yaml:"devices" json:"devices,omitempty"`
}
