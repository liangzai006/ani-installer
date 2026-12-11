# Fluent Bit 与 OpenSearch 入库初始化

此 Chart 只增加入库初始化 Hook。KK 把已有 `fluent-bit/0.58.2.tgz` 原样复制到本 Chart 的 `charts/fluent-bit-0.58.2.tgz`，不下载依赖、不修改官方 Chart。采集配置放在 `fluent-bit` 下，Release 和采集器名称仍为 `ani-fluent-bit`。

ANI 安装统一使用 OpenSearch。pre-install/pre-upgrade Job 挂载同命名空间的 `ani-opensearch-admin-tls`，配置原管道、索引模板及已有索引。使用原生离线清单已有的 nats-box 镜像，不需要 Kubernetes API 权限。成功后删除临时 Job 和脚本 ConfigMap；失败保留以供查看，重跑应用同一配置。管理员证书不挂载给采集器。

历史日志、采集游标、缓冲目录、模板的分片/副本及其他设置保持原行为；已有原始 Kubernetes ID 字段不改变类型，不删除或重建索引。
