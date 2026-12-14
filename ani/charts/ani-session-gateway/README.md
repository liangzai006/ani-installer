# Session Gateway

Chart 安装 Session Gateway，并通过前置 Hook 准备 Redis 连接凭据和票据密钥。

新版租户会话清理预检依赖上游的 Redis 会话索引迁移。确认所有旧版本写入实例
已停止、所有写入实例已切换到新版本后，使用 Deployment 中的原生入口执行一次：

```sh
kubectl -n ani-system exec deployment/ani-session-gateway -- \
  /session-gateway tenant-index-migrate -writer-cutover-id '<确认写入实例切换后的标识>' -timeout 10m
```

命令沿用容器的 `REDIS_URL`。首次安装且 Valkey 为空时，也需由运维确认写入方并执行这一步，租户会话清理才可用。失败续跑须使用相同标识。安装本身可先完成。

Chart 放行 WebSocket 端口 8080，供 Console 代理和外部 NodePort 使用。控制端口 9090 只接收同命名空间 Governance 服务的请求。KK 传入集群实际 DNS 地址，Helm 安装时读取 Kubernetes API 的 Service 和后端地址。切换控制面地址后需要升级此 Release 以刷新网络策略。
