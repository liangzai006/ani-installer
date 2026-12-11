# Session Gateway

Chart 安装 Session Gateway，并通过前置 Hook 准备 Redis 连接凭据和票据密钥。

新版租户会话清理预检依赖上游的 Redis 会话索引迁移。确认所有旧版本写入实例
已停止、所有写入实例已切换到新版本后，使用 Deployment 中的原生入口执行一次：

```sh
kubectl -n ani-system exec deployment/ani-session-gateway -- \
  /session-gateway tenant-index-migrate -writer-cutover-id '<确认写入实例切换后的标识>' -timeout 10m
```

执行时沿用容器已有的 `REDIS_URL`。失败续跑使用相同的标识；该迁移完成前，
租户会话清理预检会返回不支持。安装流程本身不等待此操作。
