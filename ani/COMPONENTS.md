# ANI 组件与安装归属

当前 ANI 安装使用 KK3.1 原生 Cluster、Manifest、Registry、artifact 和 Module/Task，不调用 Addons 或 KubeSphere 安装流程。默认参数位于所属 Chart，现场配置由原安装任务传入；能够由 Helm 管理的组件初始化随所属 Chart 执行。以下描述当前源码归属。

| 安装阶段 | 组件 | 当前归属与行为 |
| --- | --- | --- |
| 节点与集群 | 系统依赖、containerd、etcd、Kubernetes、DNS | 沿用 KK3 原生创建流程，默认 Kubernetes v1.35.11；系统依赖通过原生 ISO 和 `--with-packages` 安装。 |
| 离线仓库 | Registry、CA、镜像导入 | 沿用 `init registry`、artifact 导出和镜像导入；业务 Harbor 是后续独立实例。 |
| 主网络 | KCN、OVN/OVS、CNI、CRD | 接在原生网络阶段，按现场网卡、网段及 MTU 配置；增删节点沿用原网络更新，不执行额外通信验收负载。 |
| 多网卡与 Gateway | Multus、Gateway API、Envoy Gateway | 接在 KCN 网络阶段，按配置启用；共享 Gateway API、控制器及 GatewayClass 随对应 Chart 管理。 |
| 存储 | Rook、Ceph CSI、RBD、CephFS、工具箱 | 接在原生存储阶段；同一拓扑续装复用已识别的 Ceph FSID。普通 PVC 使用默认 `ani-block`，ModelDev 共享工作空间使用 `ani-cephfs`。 |
| 可选对象存储 | Ceph RGW | 默认 Milvus 使用 RustFS；选择 RGW 时，原 Milvus 存储准备 Task 安装 `ani-ceph-rgw`，共享证书、对象存储和桶 StorageClass 由其管理；Milvus OBC 随 Milvus Chart 创建。 |
| 快照 | Snapshot Controller、CSI 快照 CRD、快照类 | 固定在存储之后、业务之前安装；Ceph 方案同时创建 RBD、CephFS 快照类，保留已有资源归属检查，不提交快照验收负载。 |
| 证书 | cert-manager、根 CA、`ani-ca`、服务证书 | 先安装 cert-manager 和共享 CA；各服务的 Certificate 随所属 Chart 创建，由 cert-manager 签发。 |
| 数据与消息 | PostgreSQL、Valkey、NATS | 各自 Chart 部署实例并复用凭据；业务库、角色和 DSN 由业务 Chart 前置 Hook 准备。NATS 使用持久 Token 和 JetStream，不增加安装验证 Job。 |
| 对象存储 | RustFS、桶、身份、TLS、CORS | RustFS Chart 部署服务；Resource、Model、ModelDev、KFP、Milvus、KB 的对应 Chart/准备 Release Hook 管理初始化，复用原凭据和桶。 |
| 向量数据库 | Milvus、etcd | 原 Module/Task 安装 Milvus Chart；RustFS 与 RGW 选择仍使用已有配置，默认不执行向量专项验证。 |
| 指标 | metrics-server、kubelet CA | 沿用 kubelet 服务端证书准备及原 Chart 安装；扩容复用节点证书步骤。 |
| 业务仓库 | Harbor、Trivy 普通库和 Java 库 | 原 Module/Task 处理 Chart、节点信任及项目；Trivy 数据库随原生镜像清单收集，安装时写入缓存卷。 |
| 虚拟化与调度 | KubeVirt、CDI、Volcano、GPU/HCU/登临插件、Kata | 复用各自 Module/Task 与 Chart；按节点 `gpu` 配置自动启用对应设备插件与运行时，不在安装时提交 GPU 或 VM 验收工作负载。 |
| 监控日志 | Prometheus、OpenSearch、Fluent Bit、Observability | OpenSearch 的安全、首次重启及索引初始化已归入其 Chart Hook；Fluent Bit 管理映射和 pipeline，Observability 管理日志读取身份、来源配置和业务指标记录规则，包括租户 CPU、内存及 GPU 用量。 |
| Notebook 与训练依赖 | Notebook Controller、Trainer、JobSet、KFP | 按既有阶段安装 Chart；KFP 控制桶由共享存储准备 Chart 管理，安装期间不执行训练。 |
| 推理依赖 | Gateway API 推理扩展、LWS、Higress、KServe、LLM 控制器 | CRD、控制器、Gateway 和 WASM 插件随对应 Chart 安装；插件和业务镜像使用现场 Registry。 |
| ANI 业务 | Resource、Session Gateway、Accelerator、Model、ModelDev、Inference、KB、Console、Boss | 按原 Module 顺序调用 Chart；数据库迁移、证书和可归入 Helm 的初始化随 Chart 执行。ModelDev 的集群内 Job 编译四套模板后直接发布到 KFP。 |
| 最后业务服务 | Governance | 仍最后安装；Chart 先迁移，再运行原生管理员初始化和 Deployment。接口、权限及初始管理员由新版 Gov 自身 seed 提供，末尾保留原集群登记。 |
| 离线材料 | 镜像、Chart、SQL、ModelDev 编译材料、系统 ISO | 继续由原生 Manifest 和 `aniassets` 收集，不另加资源格式或单独工具镜像 tar。 |

Resource StorageRuntime、Inference 卷引用 CRD 及客户端配置随各自组件安装。镜像版本以[离线镜像清单](manifest.example.yaml)为准。

`acc-bootstrap` 保持独立手动执行。真实增删节点、RGW、训练、推理、GPU、VM、持久性及故障恢复不作为新增安装检查或 Task 加入主流程。
