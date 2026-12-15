# ani-model

安装到 `ani-system`。`helm upgrade --install` 依次准备或复用数据库凭据、
创建 Model 专用数据库和账号、执行 Atlas 表结构迁移，再部署 Model。
Chart 不安装 PostgreSQL、S3，也不依赖 Inference。

公共 cert-manager 和 `ClusterIssuer/ani-ca` 要先就绪。Chart 默认申请 Model 服务端证书。
PostgreSQL 实例及其管理员 Secret、S3 凭据需要先就绪。直接 S3 在二进制里用 `ANI_MINIO_*`
读取。部署默认通过 `inference.grpcAddress` 指向集群内 Inference gRPC，并使用本 Chart 签发的客户端证书。

安装命令见 [ANI 安装说明](../../README.md)。

## 离线平台接入

Chart 0.1.2 为服务、迁移和导入镜像分别提供 `image.digest`、
`migration.image.digest`、`import.jobImage.digest`。填写 `sha256:` 加 64 位小写
十六进制摘要时，生成 `repository@digest`；留空则继续使用原来的 `repository:tag`。
镜像及迁移客户端都须提前放入目标集群可用的离线仓库。

本 Chart 的 `pre-install,pre-upgrade` Hook 先运行 `database/` 中的建库、账号及默认授权迁移（客户端复用 PostgreSQL 和 nats-box 镜像），
业务迁移 Job 运行服务镜像的 `export-migrations /work`，将 `atlas.hcl` 和包含 SQL、`atlas.sum` 的 `migrations/` 目录导出到同一个内存卷。
Atlas 在 `/work` 校验迁移，再按 `/work/atlas.hcl` 和 Hook 注入的运行角色执行迁移。
通过 KK 使用本版需要重新编译包含 Task 删除的 KK；直接 Helm 安装使用本 Chart 即可。

建库 Job 在 `database.server.namespace` 中运行，挂载该命名空间原有的管理员 Secret。
其临时 ServiceAccount 仅能读取、更新业务命名空间中指定的两个数据库 Secret。
SQL 不包含密码；Job 从 Secret 中的 DSN 取出密码，通过数据库连接参数传给角色创建 SQL。
临时连接文件放在内存卷，Job 成功后随 Hook 清理。

新环境创建的业务凭据 Secret 仅包含 `dsn`，并长期保留；已有 Secret 的密码、其他字段及归属不变，只统一 DSN 的 `application_name` 为
`ani-model` 或 `ani-model-migration`。同版本重跑及升级复用原来的密码。全新环境从第一份 SQL 开始，由 Atlas 记录执行进度；后续升级只执行新增迁移，失败续装沿用 Atlas 已有进度。不转换或接管旧安装方式的迁移记录。
修改业务表结构时追加新的版本化 SQL，更新对应 `atlas.sum`，不重写已发布迁移。

**从旧版升级前**，先暂停新导入，排空在途任务，停止旧写入进程并备份数据库。Helm 前置 Hook 会在更新 Deployment 之前执行，无法代替停写。用只读连接检查已绑定模型版本的旧任务。

```sql
SELECT tenant_id, id, model_version_id, status, lease_epoch, attempt_count
FROM public.model_import_tasks
WHERE model_version_id IS NOT NULL
  AND (status = 'importing'
    OR (status = 'pending' AND (lease_epoch > 0 OR attempt_count > 0)));
```

如果已应用 `20261212022820`，在上述条件中加上 `AND execution_generation = 0`。有结果时，迁移 `20261214032500` 会中止并保留任务。按[上游升级说明](https://cnb.cool/ani-stack/ani-model-service/-/blob/ba7a4671c0805c08ec6aba8ac1a09bcfba08ff3c/deploy/README.md)核对原任务、Job、卷和产物，确认排空后再续装。不要直接改任务状态或删除迁移记录。

`database.existingSecret` / `secretKey` 只供服务读取运行 DSN。可用
`database.migrationSecret` / `migrationSecretKey` 为迁移 Job 提供独立 DDL 账号；
`migrationSecretKey` 为空时使用 `secretKey`。

ANI 安装使用 PostgreSQL 17、RustFS 和 `ClusterIssuer/ani-ca`。导入临时 PVC 的
`import.storageClass` 默认留空，由集群默认 StorageClass 供应。
RustFS 开启原生 HTTPS，需要 `storage.direct.secure=true` 和可信 CA；endpoint
只填写 `host:port`。`inference.grpcAddress` 保持空即可单独运行 Model。
这些参数映射不表示新环境的数据库迁移、S3 兼容性或 Governance 接入已经通过验收。

目录检索默认使用 Hugging Face 和 ModelScope 的官方 API。现场使用兼容镜像站时，
可在 `spec.ani.model.import` 设置 `huggingfaceBaseURL` 或 `modelscopeBaseURL`。

租户关闭时，Model 通过客户端证书身份 `ani-modeldev-service` 接受 ModelDev
收尾原有训练登记。Model 按业务自身的上传时限判断能否清退。默认安装下，PURGE 和
零资产 RETAIN 的预检都会在停写前返回 `UPLOADS_NOT_QUIESCED`。

当前 Model 使用直接 S3 存储时，`storage.finetuningMaxContentBytes` 默认
为 4 GiB（4294967296 字节），可覆盖为介于 1 和 9223372036835377151
之间的整数。它是微调模型内容检查的上限，并非对象存储或模型上传总容量限制；
后续部署 ModelDev 时，其 `runtime.limits.max_content_bytes` 必须使用相同值。

## Installer 内的 S3 HTTPS 入口

默认使用集群内 `ani-rustfs-svc.ani-platform.svc.cluster.local:9000`，
在线导入任务通过此地址访问 RustFS；手动上传链路后续再处理。
`s3Service.enabled=true` 时，此 Chart 在 RustFS 所在命名空间管理一个
`ani-model-s3` NodePort Service，直接选择 RustFS Pod 的 9000 S3 端口。
不创建额外代理 Pod，不暴露 9001 管理控制台，不依赖 Higress。
此可选入口默认不启用。若后续需要客户端直传，还需统一考虑访问地址、
证书和 CORS；`s3Service.namespace`、`s3Service.nodePort` 分别指定命名空间和端口。
