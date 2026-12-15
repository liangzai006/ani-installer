/*
 Copyright 2021 The KubeSphere Authors.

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

package templates

import (
	"text/template"

	"github.com/lithammer/dedent"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/util"
)

// Cluster defines the template of cluster configuration file default.
var Cluster = template.Must(template.New("Cluster").Parse(
	dedent.Dedent(`
apiVersion: kubekey.kubesphere.io/v1alpha2
kind: Cluster
metadata:
  name: {{ .Options.Name }}
spec:
  hosts:
  - name: node1
    address: 172.16.0.2
    internalAddress: 172.16.0.2
    # NVIDIA 节点按需填写；未填写不安装 GPU 插件。
    # gpu: nvidia
    user: ubuntu
    password: "Qcloud@123"
  - name: node2
    address: 172.16.0.3
    internalAddress: 172.16.0.3
    user: ubuntu
    password: "Qcloud@123"
  roleGroups:
    etcd:
    - node1
    control-plane: 
    - node1
    worker:
    - node1
    - node2
    registry:
    - node1
  controlPlaneEndpoint:
    ## Internal loadbalancer for apiservers 
    # internalLoadbalancer: haproxy

    domain: lb.ani.local
    address: ""
    port: 6443
  kubernetes:
    version: {{ .Options.KubeVersion }}
    clusterName: cluster.local
    autoRenewCerts: true
    containerManager: {{ .Options.ContainerManager }}
    kubeletConfiguration:
      serverTLSBootstrap: true
    nodelocaldns: true
  system:
    timezone: Asia/Shanghai
    debs:
    - nvidia-container-toolkit
    - jq
    - python3
    - python3-yaml
  etcd:
    type: kubekey
  network:
    plugin: kcn
    kubePodsCIDR: 10.233.64.0/18
    kubeServiceCIDR: 10.233.0.0/18
    kcn:
      # 按现场网卡和节点网段修改。
      managementInterface: eth0
      # 按底层网络 MTU 配置；未填写时沿用 KCN 默认值。
      # mtu: 1320
      encapNetworks:
      - 172.16.0.0/24
      intranetNetworks:
      - 172.16.0.0/24
      - 10.233.64.0/18
      - 10.233.0.0/18
      managedDevices: []
      gateway:
        enabled: true
    multusCNI:
      enabled: true
  storage:
    # 使用 --with-local-storage ceph 时，填写实际空数据盘。
    ceph:
      replicaSize: 1
      makeDefaultStorageClass: true
      nodes:
      - name: node1
        devices:
        - /dev/disk/by-id/REPLACE_WITH_DATA_DISK
      - name: node2
        devices:
        - /dev/disk/by-id/REPLACE_WITH_DATA_DISK
  dns:
    # 与 Registry 节点地址及 privateRegistry 一起修改；已有 DNS 解析时可移除。
    dnsEtcHosts: |
      172.16.0.2 docker.ani.local
  registry:
    privateRegistry: docker.ani.local
    namespaceOverride: ""
    registryMirrors: []
    insecureRegistries: []
  ani:
    # 可选：现场 Hugging Face、ModelScope 镜像站地址。
    # model:
    #   import:
    #     huggingfaceBaseURL: ""
    #     modelscopeBaseURL: ""
    # 可选：按现场真实上传时限配置；未填写时沿用 Chart 缺省值。
    # kb:
    #   uploadClose:
    #     legacyMaxTTLSeconds: 0
    #     maxRequestDurationSeconds: 0
    #     maxRequestDurationVerified: false
    resource:
      vpcCIDRs: []
      # 为已有租户补充资源和镜像访问权限时填写命名空间。
      tenantNamespaces: []
      mediaNamespaces: []
      instance:
        enabled: true
      vm:
        enabled: true
        defaultDNSServers:
        - 114.114.114.114
        # 留空使用集群默认 StorageClass。
        mediaStorageClass: ""
        imageUpload:
          # 有独立上传入口时配置；留空沿用 Chart 默认值。
          externalUploadOrigin: ""
    public:
      consoleURL: ""
      bossURL: ""
      sessionWebSocketURL: ""
      harborURL: ""
    inference:
      # 按现场配置挂载及租户授权；空列表不增加宿主机目录。
      hostPathMounts: []
      hostPathGrants: []
      gateway:
        publicBaseURL: ""
  addons: []

    `)))

// Options defines the parameters of cluster configuration.
type Options struct {
	Name             string
	KubeVersion      string
	ContainerManager string
}

// GenerateCluster is used to generate cluster configuration content.
func GenerateCluster(opt *Options) (string, error) {
	return util.Render(Cluster, util.Data{
		"Options": opt,
	})
}
