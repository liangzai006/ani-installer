# KubeKey 3.1 存储接入

存储沿用 KK3.1 原生 `--with-local-storage` 入口，在 Kubernetes 和网络就绪后、ANI 基础服务之前安装，不依赖 Addons 或 KubeSphere。

## 选择入口

| 参数 | 行为 |
| --- | --- |
| 不传 `--with-local-storage` | 不安装 LocalPV 或 Ceph，使用现场已有的存储。 |
| `--with-local-storage` | 沿用裸参数含义，选择 LocalPV。 |
| `--with-local-storage local` | 显式选择 LocalPV。 |
| `--with-local-storage ceph` | 安装 Ceph、块存储和 CephFS，不再安装 LocalPV。 |
| `--with-local-storage=false` | 不安装本地存储；原布尔值 `true` 仍等同 LocalPV。 |

Ceph 参数仍在原生 `spec.storage.ceph` 中，不增加独立配置文件。节点名和磁盘由现场提供；下例仅说明字段：

```yaml
storage:
  ceph:
    replicaSize: 3
    makeDefaultStorageClass: true
    nodes:
      - name: node1
        devices:
          - /dev/vdb
      - name: node2
        devices:
          - /dev/vdb
      - name: node3
        devices:
          - /dev/vdb
```

LocalPV 继续使用 `spec.storage.openebs.basePath`。Ceph 默认块存储类为 `ani-block`，共享文件存储类为 `ani-cephfs`；普通业务 PVC 不指定类，ModelDev 共享工作空间使用 `ani-cephfs`。LocalPV 不提供 CephFS 的共享能力。

## 原生安装阶段

1. 在统一安装前置阶段核对声明的节点、磁盘及已有 Ceph 状态。新盘检查挂载、分区、签名及系统盘关联；相同节点和设备拓扑已有 Ceph 时，读取其 FSID 并识别属于它的 BlueStore 标签，供原流程续装。不会自动擦盘或接管其他集群的数据盘。
2. 继续原生节点、运行时、etcd、Kubernetes 和 KCN 网络安装。
3. 存储阶段安装 Ceph CRD、公共资源、CSI Operator 和 Rook Operator，沿用必要的控制器及 CR 就绪等待。
4. 按声明的节点和设备创建或更新 CephCluster，随后创建块池、CephFS 和两个 StorageClass。Rook 会初始化声明的新数据盘。
5. 按 `makeDefaultStorageClass` 将 `ani-block` 设为默认；如果已有其他默认类，保留原冲突处理，不自动改写其他类。
6. 存储就绪后安装 CSI 快照 CRD 和控制器；Ceph 方案同时创建 RBD、CephFS 快照类。随后继续 cert-manager、数据库、对象存储及 ANI 业务流程；Governance 服务最后安装。

磁盘预检在 `cmd/kk/pkg/plugins/storage` 原 Module/Task 中，Ceph 资源使用其嵌入模板。没有把整个 Ceph 基础安装改造成新增 Helm 任务，也不提交临时 PVC、Pod 或读写测试负载。

## Milvus 的可选 RGW

Ceph 基础块存储和 CephFS 不会自动启用 RGW；Milvus 默认使用 RustFS。仅在现有 Milvus Chart 的 `externalS3.host` 选择 `rook-ceph-rgw-ani-store.rook-ceph.svc.cluster.local`、`port` 选择 443 时，原 Milvus 存储准备 Task 才进入 RGW 分支。

- `ani-ceph-rgw` Chart 管理 `ani-rgw-server` Certificate、`ani-store` CephObjectStore 和 `ani-rgw-retain` StorageClass。证书仍通过 `ani-ca` 签发，因此在 cert-manager 和 CA 安装之后准备 RGW。
- Ceph 副本数继续从现场 `spec.storage.ceph` 传入；未指定时沿用最多三个存储节点的原计算规则。其他固定参数位于 Chart 中。
- Milvus Chart 管理 `ani-milvus-objects` ObjectBucketClaim，保留原桶名和 `Retain` 策略，Pod 引用 Rook 生成的原凭据键；原 Helm 就绪等待覆盖桶凭据尚未准备好的情况。
- 原资源以同名对象随 Release 更新，不在 Go 中生成临时 YAML 或单独 apply；没有新增 Module、Task、工具镜像或验证 Job。默认 RustFS 准备逻辑不变。

这次迁移面向原流程的新建与同一 Helm Release 续装；不增加对旧 Go apply 资源的自动接管，也不执行存储提供方切换。

## CSI 快照

Snapshot Controller 和快照 CRD 固定在存储之后、业务之前安装。选择 Ceph 存储方案时，同时创建 Ceph RBD 与 CephFS 的 Retain 快照类；LocalPV 方案安装公共快照组件，不创建 Ceph 专用快照类。已有快照资源的归属检查继续保留，不另加创建或恢复测试任务。

共享读写、快照恢复、VM 与训练工作负载不纳入存储安装。

安装入口与配置说明见[ANI 安装说明](README.md)。
