# ANI Accelerator Chart

本 Chart 沿用 KK3.1 Accelerator Module/Task 安装。源码对应 CNB `ani-stack/ani-accelerator-service` 的 `10b02211ff75d0e3180a3e49e9049a18a8bf86a8`，业务镜像为 `docker.changqingyun.cn/ani/ani-accelerator-service:main-10b0221-atlas`。固定默认值保存在 Chart，现场 Registry 由 KK 原有配置传入。

## 安装和迁移

数据库沿用 `ani_accelerator` 和平台 PostgreSQL 17.11。已有数据库准备 Hook 同时完成建库、授权与业务迁移，不新增 KK Module/Task，也不使用独立工具镜像。

Hook 顺序：

1. 权重 `-50/-49`：原 ServiceAccount、ConfigMap、Role/RoleBinding。
2. 权重 `-40`：创建或复用运行与迁移 DSN Secret，保留已有密码。
3. 权重 `-30`：业务镜像导出固定迁移材料；原 Atlas 镜像提供客户端；原 nats-box 准备凭据；原 PostgreSQL 容器建库、授权，业务迁移一次执行完整 SQL。
4. Helm 创建 Deployment。KK 原有 `RegisterANIAcceleratorCluster` 仍在 Helm 之后登记实际集群身份。

全新安装读取现有业务镜像 `export-migrations` 导出的完整目录 `phase2/migrations`：10 份上游原始 SQL 和上游原 `atlas.sum`。业务迁移只调用一次 `atlas migrate apply`，从 B0 顺序执行到 F（`20261208024724`），每份 SQL 分别提交并记录进度。

安装只导出和执行固定材料，不临时 hash、裁剪 SQL 或按数量迁移。HCL 和会话预检 SQL 从同一上游提交同步到 `database/`，通过只读 ConfigMap 挂载；业务 SQL 仍来自业务镜像。

`database/inputs` 中两份 ASCII 输入由上游 GPU/集群身份工具在独立的真实空库准备：同名数据库、PostgreSQL 17.11、B0 与 D13 真实状态。没有使用上游 `testdata` 样例。输入只描述全新空库；D10/D14 仍由上游 SQL 对实际源行、版本与结构进行核对。已有历史数据的旧序列接管须按上游运维流程另行准备，安装器不猜测映射或跳过转换。

迁移使用 `--tx-mode file`、线性执行及专用 `atlas_acc` 记录。Hook 按上游要求设置迁移 LOGIN 的数据库会话窗口，执行原只读预检，退出时恢复原有设置。迁移连接 URL 不含密码，密码保存在内存卷的私有 `PGPASSFILE`；管理员和迁移凭据均不进入业务 Deployment。

同版本重跑、失败续装仍使用这一 Hook 和完整迁移目录，由 Atlas 根据已有记录跳过已完成的版本，安装器不再查询 D13 状态或拆分阶段。成功清理临时 Hook 资源；失败保留 Job，原始迁移诊断位于其 `/work/migration.diagnostic`。

## 运行配置

服务镜像入口为 `/app/bin/server`，Chart 使用 `-conf /etc/ani-accelerator`。运行容器保持 UID/GID 65532、只读根文件系统；现有 PostgreSQL initContainer 将投射 DSN 复制为私有普通文件。

| Secret | 用途 |
| --- | --- |
| `ani-accelerator-database / dsn` | 受限运行账号连接 |
| `ani-accelerator-migration / dsn` | 仅数据库 Hook 使用的迁移 LOGIN，可切换到 owner/runtime 角色 |
| `ani-accelerator-cursor / cursor-key` | 原持久 cursor 密钥，升级保留 |
| `ani-accelerator-server-tls` | 服务端证书和 CA |
| `ani-accelerator-client-tls` | ACC 调用 Obs 的客户端证书 |

证书由前置安装的 cert-manager 和 `ani-ca` 管理。服务端身份为 `ani-accelerator-service`，受信客户端使用当前 Chart 中已登记的单 DNS SAN 身份，不再挂载旧 owner 公钥。

Service 使用集群内地址，gRPC/admin 端口为 19090/19091。节点供给和设备库存由现有 Kubernetes provider、Obs 接口处理；Kubernetes 身份、投射 Token 和 RBAC 沿用现有 Chart。安装不创建 GPU 工作负载。
