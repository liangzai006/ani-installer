# ANI 在 KubeKey 3.1 上的安装

本地 Web 安装入口：`kk web --work-dir <原安装目录>`。使用方式和代码说明见 [Web 安装入口](WEB-INSTALLER.md)。

ANI 安装代码按组件放在 `cmd/kk/pkg/ani/<组件>/`：各自的 `module.go` 声明任务，`tasks.go` 实现安装动作；数据库、证书或运行准备代码与所属组件同目录。创建集群和增删节点直接引用组件 Module。公共材料路径、Registry 参数及执行工具留在 `internal/shared`，其中没有组件安装任务。安装动作不再通过组件名称分支或拼接 Chart/Release 名称。

ANI 使用 KK3.1 原有的 Cluster、Manifest、Registry、artifact 和 Module/Task，没有引入 KK4 的 Config/Inventory/Role 或外层交付结构。当前 Resource、Inference 和 Governance 主镜像使用下文列出的卷挂载临时镜像，其余业务镜像沿用 `1.7.4-20261204`。

默认参数仅维护在对应 `ani/charts/<组件>/values.yaml`。已移除 `ani/values/`，安装不再传 `--values` 或生成临时 values YAML；现场 Registry、集群标识和公开入口等通过 Helm `--set-string` 传入，布尔值、列表等按类型传入。OpenSearch 安装直接设置 `global.dockerRegistry`；安全初始化、首次重启和日志索引配置由本 Chart 的 `post-install,post-upgrade` Hook 完成，KK 不再单开初始化 Task 或端口转发。安全 Job 复用主服务镜像，配置 Job 使用材料清单中已有的 nats-box 镜像；默认保留时间在 Chart 的 `initialization.retentionDays` 中设为 3 天。已有账号和完成记录复用，完成后重跑不再次初始化安全索引或重启；已有日志模板及 Fluent Bit 映射保留，保留策略通过 OpenSearch 原生版本参数更新。已移除“读取整份 Chart 默认值、修改、再比较生成 Helm 参数”的安装路径。

各组件 Chart 直接传递现场参数，由 Chart 模板解析完整镜像地址。NATS 使用原 `global.image.registry`，Higress 自身及插件使用 `global.hub`；其余组件使用 `global.imageRegistry`。Fluent Bit 包装 Chart 保留官方依赖压缩包，额外向依赖原有 image 参数传递现场 Registry。迁移 Job、子 Chart、KServe 下发的运行镜像和监控 Operator 的镜像参数也使用相同映射。RustFS CORS、Governance CORS 和监控标签在各自 Chart 中合成；Volcano 从自身配置文件生成调度配置，增删 GPU 节点时仍保留已安装的自定义配置。ModelDev 保留安装期编译和材料准备，四流程发布改为安装后的手动步骤；其 JSON 结果只转换实际运行参数，不再回传整份默认配置。

数据库/凭据准备、Harbor API、Resource 初始化、前置配置核对和 ModelDev 编译仍按原流程读取所需的 Chart 配置合同；它们与安装入口读取默认值后再重写的处理不同，这些准备职责留在原流程，不另增安装任务。

## 配置入口

默认 Kubernetes 版本为 `v1.35.11`，原生版本支持列表及二进制校验表已包含 `v1.35.0`～`v1.35.11`。Pause、CoreDNS 继续由 KK 的 `GetImage()` 按 Kubernetes 版本选择：1.35 使用 `pause:3.10.1` 和 `coredns:v1.13.1`。基础镜像源使用 `docker.changqingyun.cn/kubercon`，安装时仍由 `spec.registry.privateRegistry` 指向现场 Registry；原生 artifact 收集、导入及安装流程不变。

镜像仓库和命名空间不再由 `KKZONE` 切换，使用组件原有镜像定义及现场 Registry 配置。二进制下载统一使用原项目的官方发布源，`KKZONE` 不再切换下载地址。

`kk create config` 默认生成 ANI 配置，包含 KCN、Multus、Kata、kubelet 服务端证书申请、Registry 和 Ceph 配置入口。节点地址、网卡、网段、Registry DNS 记录及磁盘占位仍须按现场填写；存储继续通过原有 `--with-local-storage` 参数选择。

原生版本列表及校验表增加 `v1.34.13`，Manifest 同时包含该版本的二进制和基础镜像，用于 1.33 → 1.34 → 1.35 的原有逐级升级。默认新装版本仍为 `v1.35.11`。1.34 的 Pause、CoreDNS 和 kubeadm etcd 镜像版本按该版本官方常量选择。

普通镜像导入与 KK 基础镜像安装共用原生 `namespaceOverride`；ANI 默认留空，保留各组件原有命名空间，只通过 `privateRegistry` 替换仓库地址。KCN 对非空 `namespaceOverride` 的原有不支持限制保持不变。旧镜像同步脚本及其专用 GitHub 工作流已删除。

- [Cluster 配置](cluster-native.example.yaml)：节点、角色、网络、存储及 ANI 对外地址。
- [原生 Manifest](manifest.example.yaml)：Kubernetes、系统依赖 ISO、组件镜像及业务镜像。
- [组件与安装归属](COMPONENTS.md)：各组件安装阶段与职责。
- [存储接入](storage-integration.md)：LocalPV、Ceph、可选 RGW 及快照说明。
- [ModelDev 接入](modeldev-integration.md)：镜像登记、存储、离线编译和安装后的四流程发布。

`spec.registry.privateRegistry` 是安装镜像仓库入口。`spec.ani.public` 配置 Console、Boss、Session Gateway 和 Harbor 的用户访问地址；`spec.ani.inference.gateway.publicBaseURL` 配置模型调用入口，`spec.ani.resource.vpcCIDRs` 配置 VPC 网段。内部通信使用 Chart 中的 Service 域名和固定端口，安装程序传入实际 Registry 与运行身份。

原生 `kk create config` 与 Cluster 示例已列出当前支持的现场入口，不为尚未实现的能力增加配置项：

| 配置 | 使用位置 |
| --- | --- |
| `hosts`、`roleGroups`、`network.kcn`、`storage.ceph` | 原生节点、网络和存储阶段；网卡、MTU、网段、节点及磁盘按现场调整。 |
| `dns.dnsEtcHosts` | 私有 Registry 域名没有实际 DNS 解析时，供 Pod 使用；与 Registry 地址一起修改。 |
| `ani.resource.tenantNamespaces`、`mediaNamespaces` | 为列出的已有租户命名空间准备 Resource 与镜像访问权限。 |
| `ani.resource.instance.enabled`、`vm.enabled` | 传给 Resource 及 Governance 的既有实例、VM 开关。 |
| `ani.resource.vm.defaultDNSServers`、`mediaStorageClass` | VM 默认 DNS 和镜像介质存储类；存储类留空使用集群默认值。 |
| `ani.resource.vm.imageUpload.externalUploadOrigin` | Resource 上传会话地址，留空沿用 Chart 默认地址；Console 默认提供镜像上传代理。 |
| `ani.inference.aiProxy.enabled` | Higress AI Proxy 插件开关。 |
| `ani.inference.hostPathMounts`、`hostPathGrants` | 分别传给 Inference 挂载声明和 Governance 租户授权；默认空列表。 |

GPU 节点通过已有 `hosts[].gpu` 指定，Toolkit 使用 `system.debs`；不增加新的角色组或运行时配置文件。固定的 Service 域名、端口、PVC 大小和镜像名称、版本仍留在 Chart。Milvus 默认使用 RustFS，现有可选 RGW 选择仍在其 Chart 的 `externalS3` 中，不增加新的 Cluster 字段。

Resource 初始化从 Harbor 实际配置读取机器人账号前缀，写入运行 Secret；不再固定为 `ani-`。`spec.ani.resource.vm.defaultDNSServers` 配置 VM 的默认 DNS，未填写时沿用旧安装器的 `[114.114.114.114]`。已有租户的存储访问仍通过 `spec.ani.resource.tenantNamespaces` 配置，由 Resource Chart 生成对应的命名空间 Role 和 RoleBinding。

平台已有卷挂载所需的 Resource StorageRuntime（19095）、Inference 客户端地址及双向 TLS 参数已接入各自 Chart；Inference 地址从实际 `ani-resource-grpc` Service 读取。安装和升级会先应用包含 `spec.volumeMounts` 的 Inference CRD。包含 StorageRuntime、卷引用和 Instance 012 的三个临时业务镜像已同步到所属 Chart 和原生 Manifest；它们来自 `/root/ani-stack/` 工作区，尚未作为 `1.7.4-20261204` 正式镜像发布。

当前业务源码对齐主干后，卷引用迁移已顺延为 Instance 013，主干的 012 用于请求键回收。
上述临时镜像仍含调整前的开发版迁移；后续成套构建后须同步 Chart 与 Manifest 镜像引用。

KCN 隧道 MTU 使用已有的 `spec.network.kcn.mtu` 按现场配置，不改全局默认值。

私有 Registry 使用仅在节点 hosts 中配置的域名时，还需通过原生 `spec.dns.dnsEtcHosts` 提供 Pod DNS 解析，供 Higress 等 Pod 内的客户端访问。有正常 DNS 解析的域名无需这项映射。

普通 PVC 使用集群默认 StorageClass；Ceph 默认块存储为 `ani-block`。ModelDev 的共享工作空间使用 `ani-cephfs`。存储按原有 `--with-local-storage` 入口选择，Ceph 磁盘由现场配置指定，不在安装中擦盘。

## 原生安装顺序

1. 使用 KK3 原有 `init registry` 和 `artifact export` 准备 Registry、镜像、Chart、系统依赖 ISO 和材料。
2. `create cluster` 依次执行前置检查、节点准备、etcd、容器运行时、Kubernetes 初始化及节点加入。
3. 网络阶段安装 KCN，并按配置安装 Multus 和 KCN Gateway；存储阶段安装 LocalPV 或 Ceph，并按配置安装快照组件。
4. 安装 cert-manager，待 CRD 就绪后由同一个 Chart 创建 ANI 根 CA 和 `ani-ca` ClusterIssuer；后续服务证书由各自 Chart 声明并通过 cert-manager 签发。
5. 安装 PostgreSQL、Valkey、NATS、RustFS、Milvus、metrics-server、Harbor、KubeVirt/CDI、Volcano、GPU 插件、监控日志、Notebook/Trainer、KFP、KServe/LWS/LLM 控制器和 Higress。
6. 使用安装前确定的同一集群 ID 准备跨组件身份和 Chart 参数，依次安装 Resource、Session Gateway、Accelerator、Model、ModelDev、Inference、Console、Boss Console，最后安装 Governance，再登记集群并保存结果。

安装时读取已有登记记录；首次安装使用 `kube-system` UID 作为集群 ID，各服务在原安装步骤中接收该 ID。登记后不再遍历服务回写 ID 或执行第二轮 Helm 升级。ModelDev 临时工作目录在其安装成功后清理。

日志统一使用 OpenSearch，不再提供日志后端选择参数。原顺序保留在 `metrics`、`opensearch`、`fluentbit`、`observability` 的组件 Module 中，日志入库及读取身份由现有 Chart Hook 准备；Governance Chart 默认启用配套日志流配置。Inference 在 Governance 安装之前创建资源，保留原有配额等待，Governance 安装后再完成关联。原生流程保留组件就绪等待，不加入 GPU/VM/推理/训练验收负载。

Higress 保留官方 Chart，其内置可观测套件和 Console 继续关闭（`global.o11y.enabled: false`、`higress-console.enabled: false`）。网关访问日志按现有模板输出到标准输出，由集群已有 Fluent Bit 采集并写入 OpenSearch；不额外安装网关日志采集容器或独立日志存储。此项不启用 Higress 的专用指标采集。

## Helm 负责的初始化

Inference、KFP、KFP Argo 和 CDI Operator 在各自 Helm 安装或升级前，先以 `kubectl apply --server-side --force-conflicts -f <chart>/crds/` 更新 CRD，再执行 Helm。回滚 Chart 不会自动回滚 CRD；回滚前须确认旧版本控制器兼容当前 CRD、已存储版本及已有自定义资源，必要时先备份和迁移资源，不能直接删除 CRD。

Resource 对象存储配置、Session Gateway 凭据、Observability 日志读取身份、Fluent Bit 索引初始化、Model/ModelDev/KFP/Milvus 的 RustFS 桶和身份、业务数据库迁移均由现有 Chart 或准备 Release 的 Hook 完成。

Milvus 默认仍使用 RustFS；可选 RGW 分支由原存储准备 Task 安装 `ani-ceph-rgw` Chart，管理共享 Certificate、CephObjectStore 和 `ani-rgw-retain` StorageClass。Milvus 的 ObjectBucketClaim 随 Milvus Chart 创建，保留原桶名、Retain 策略及 Rook 生成的凭据引用；副本数从现场 Ceph 配置传入，其他固定参数放在 Chart 中。不再在 Go 中生成临时 RGW YAML 或单独 apply，没有新增 Module、Task 或初始化 Job。

如改用 Milvus 内置 MinIO，须设置 `minio.secretKey`；Chart 不再提供弱密码默认值。默认 RustFS 安装不使用该配置。

Governance 依次执行数据库迁移、原生 `/app/bin/admin init`、Deployment。接口登记、VM 镜像权限、平台管理员网络权限及管理员账号由 Gov 自身首次初始化提供；已移除安装器的补充授权 Job、四份 SQL、对应参数和按 Release revision 强制滚动的注解。已有初始化完成标记时，Gov 原生初始化保留原数据。 本批直接使用包含这些原生 seed 的新版 Gov/Admin 镜像；未恢复安装器补充授权。Gov/Resource 的 Kubernetes RPC 发现和多副本 Pod 身份、Inference 的原生挂载配置、Ceph 容量采集随所属 Chart 同步。

Model、Inference、Governance、ACC 和 ModelDev 的表结构由各自 Chart 的 Atlas Hook 管理，共用同一个 `arigaio/atlas:1.3.0-community-alpine` 镜像。五者使用同名 `templates/hooks/database-migration.yaml`、无迁移 ConfigMap：先由业务新镜像的 `initContainer: export-migrations` 将内置的 `migrations/*.sql` 与 `atlas.sum` 导出到内存卷 `/migrations`，再由统一的 `arigaio/atlas` 主容器直接执行 `/atlas migrate apply`（凭据统一由 `DATABASE_DSN` 注入）。全新安装从第一份 SQL 开始，后续重跑、升级、跨版本升级和失败续装均由 Atlas 根据 `public.atlas_schema_revisions` 自动处理，不依赖 `kk` 即可独立 `helm upgrade`。ModelDev 原 `ani-modeldev-schema` Release 已合入业务 Chart，ACC 与 ModelDev 建库阶段统一使用 `ALTER DEFAULT PRIVILEGES` 授权。Resource 的 Instance、Network、Image、VM、Sandbox 仍由 Chart Hook 调用新版服务原生迁移入口；其中 VM 迁移还包含 Go 数据转换及源码校验，不能仅用 SQL 替代。已有凭据保留；Hook 更新运行配置后通过 Chart 的 Pod 模板更新生效，不额外增加重启 Task。

PostgreSQL Chart 只部署实例、持久卷和管理员 Secret。六个业务的专用库、账号、DSN 凭据及建库授权均由各自 Chart 前置 Hook 调用公共 Atlas 准备，已移除 Go 建库 Module/Task、数据库端口转发及重复准备实现。首次安装只在缺少 Secret 时生成 DSN；重跑、升级沿用原密码和其他 Secret 字段，仅将连接名称改为所属组件（迁移连接加 `-migration`）。Resource、Governance 的非数据库准备保留，数据库 Hook 在自身凭据生成后合入运行配置，不再要求 Go 先读数据库 Secret。Governance 管理员仍由独立的原生 `admin init` Hook 在业务迁移后执行。已移除 ACC 为旧版升级准备的停写 Hook 和专用 RBAC。

NATS 使用原官方 Chart，Token 来自持久 Secret，启用 JetStream 文件存储；已移除额外安装验证 Job。Milvus、Volcano 的附加归属检查 Task 及组件重复 StorageClass 查询已移除。默认 StorageClass 的读取仍用于生成 Resource 等组件的实际配置。

## 业务镜像与离线材料

Resource、Inference 和 Governance 主镜像通过原生 `spec.images` 收集以下已实测的 linux/amd64 临时镜像，所属 Chart 使用同一仓库路径和 tag：

| 服务 | 源镜像 |
| --- | --- |
| Resource | `docker.changqingyun.cn/ani/ani-resource-service:dev-20261204-1834` |
| Inference | `docker.changqingyun.cn/ani/inference-service:dev-20261204-1813` |
| Governance | `docker.changqingyun.cn/ani/governance:dev-20261204-1809` |

临时镜像与其他业务镜像共用原有源仓库 `docker.changqingyun.cn/ani`。离线导入沿原生规则替换源 Registry，保留 `ani/<镜像名>:<tag>`；Chart 的 `global.imageRegistry` 使用同样映射。Governance Admin、Inference gateway-authz 及其他普通业务镜像仍使用 `1.7.4-20261204`。ModelDev 的六个镜像保留其编译和材料合同要求的不可变引用，使用本批 amd64 镜像；不对其他服务增加 digest 优先逻辑。

ModelDev 来源为 CNB 提交 `ac7d034cb9100e75b2e7bf3cd2ea2ef131e8c34e`，编译器、来源记录、CPU/GPU 能力报告与本批镜像配套；离线 Python 归档内实际使用的入口及材料生成器未变化，复用原归档。安装只编译四套 KFP 模板和准备材料，平台配置的 Pipeline/Version ID 留空。首次使用前手动发布现场 IR，ModelDev 在租户 Ensure 时解析实际登记，无需回填 ID 或重启。安装期间不启动训练镜像检查或训练任务。

Chart（含默认 values）和 ModelDev 材料通过原有 artifact 收集；离线镜像使用镜像名称，不单独维护工具镜像 tar。系统包继续通过 `system.debs`、依赖 ISO 和 `--with-packages` 安装。

自研 Chart 由 KK 直接读取本地目录，因此公共镜像模板使用 `ani/hack/templates/_images.tpl` 单一来源，运行 `ani/hack/sync-common-templates.sh` 同步，`--check` 校验；不引入需要下载的 Helm 依赖。`ani/hack/verify-charts.sh` 校验所有自研 Chart 的打包规则、schema 和 Helm 渲染。

仅在 KK 程序源码或编译依赖更新、需要更新二进制时，在仓库根目录使用原有目标编译 KK：

```bash
make kk
./bin/kk version -o short
```

如果只更新镜像清单、Chart、SQL、ModelDev 材料或依赖 ISO，直接复用现有 `bin/kk`，不执行 `make kk`。重建离线包前按要求清理旧包及 artifact 导出缓存，再在同一目录执行原生离线导出；Manifest 中的 ISO 路径也以该目录为基准：

```bash
./bin/kk artifact export \
  -m ani/manifest.example.yaml \
  -o ani-artifact-amd64.tar.gz
```

## GPU 与节点管理

节点类型在 `hosts[]` 中填写 `gpu: nvidia`；节点仍属于原有 control-plane 或 worker 角色。Toolkit 使用 ISO 和 `system.debs` 安装，KK 根据每个节点的 `gpu` 字段生成对应的 containerd runtime 配置。`gpu: ascend` 当前没有对应运行时和设备插件流程。

创建、扩容及删节点复用同一个 GPU 插件 Chart。扩容按节点 GPU 类型补充配置，首次需要时启用 Volcano vGPU 调度；删节点移除对应配置，保留其他节点的分卡参数。删除最后一个 GPU 节点后，插件不再匹配任何节点。增删节点不重新安装业务服务。

`acc-bootstrap` 保持独立，可按需使用 [准备脚本](scripts/prepare-acc-bootstrap.sh)。它不属于创建或增删节点主流程；GPU 资源后续初始化仍按此前范围独立处理。

## Addons 与待验证边界

ANI 当前创建和增删节点流程不调用 Addons。历史 ANI Addons 扩展、专用示例及重复实现已移除，KK3 原生 Chart/YAML Addons 接口和原生入口保留，见 [原生 Addons 文档](../docs/addons.md)。

当前尚未处理或待实机验证项：
- **卷挂载临时镜像未转正**：Resource、Inference、Governance 三个临时镜像尚待正式版发布并重新导出离线包。
- **1.7.4 新路径待实装验证**：新版离线包部署、ModelDev 部署后手动发布 4 套 KFP 流程、以及可选 Milvus RGW（`ani-ceph-rgw`）尚无实机验证结果。
- **历史现场观察项**：此前 1.7.3 实装中 ModelDev 推 Harbor 曾偶发 HTTP 500（续装未复现、根因未定位）；Ceph 就绪但存在认证密钥类型相关 `HEALTH_WARN`。
- **主流程外验收项**：真实增删节点、GPU/VM/训练/推理业务负载验收与独立手动执行的 `acc-bootstrap` 不在安装主流程内。
