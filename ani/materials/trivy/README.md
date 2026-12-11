# Trivy 离线数据库材料

两份数据库通过 [原生 Manifest](../../manifest.example.yaml) 的 `spec.images` 声明，分别使用 `aquasecurity/trivy-db:2` 和 `aquasecurity/trivy-java-db:1`，不要求用户提供独立 tar 或 Addons 扩展字段。

原生 artifact 导出保存当次镜像快照。安装时依据索引从 Cluster 的 `privateRegistry` 读取 OCI 数据层，准备 Harbor Trivy 缓存卷；持久缓存绑定沿用现有实现。认证及 TLS 使用 KK Registry 配置。

[Harbor values](../../charts/harbor/values.yaml) 配置服务和缓存卷；公开 API 不再包含旧的 AddonTrivyDatabase 类型。真实扫描业务不作为安装完成条件。
