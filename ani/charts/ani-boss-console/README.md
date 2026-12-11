# ANI Boss Console Helm Chart

此 Chart 部署现有 Boss Console 镜像，创建 Deployment、Service 和 Nginx ConfigMap。
Governance、数据库、证书签发者及其他业务服务由各自安装流程提供。

## 安装前准备

- 准备已发布的 Boss Console 镜像，设置 `image.repository` 及 `image.tag` 或 `image.digest`。
  digest 优先；Chart 不默认使用 `latest` 或 `dev`，也不会构建镜像。
- 离线环境先导入镜像，并配置节点对镜像仓库的信任；私有仓库设置 `imagePullSecrets`。
- 确认集群 DNS 可用。Nginx 在请求时解析 Governance 地址，因此 Boss Console 可以先于 Gov 安装；Gov 未就绪时业务 API 暂不可用。
- 核对 kubeconfig 当前 context，确认命名空间及 NodePort 没有资源冲突。

## 安装

在仓库根目录复制示例到不入 Git 的现场文件，替换真实镜像和后端地址：

```bash
cp charts/ani-boss-console/values-nodeport.example.yaml values.boss.local
# 编辑 values.boss.local，替换 REPLACE_WITH_PUBLISHED_TAG 等现场参数。
helm lint charts/ani-boss-console --strict -f values.boss.local
helm template ani-boss-console charts/ani-boss-console \
  --namespace ani-system -f values.boss.local
helm upgrade --install ani-boss-console charts/ani-boss-console \
  --namespace ani-system --create-namespace \
  -f values.boss.local --wait --timeout 5m
```

示例使用 `NodePort: 30082`，入口为 `http://<节点 IP>:30082`。
默认 values 使用 ClusterIP，可通过 NOTES 中的 port-forward 命令访问。
安装前先查看 `helm list -n ani-system` 和已有资源；旧手动清单创建的同名资源需另行
确定接管方式，Chart 不自动覆盖它们。

Governance 的 Boss origin、Cookie 和外部 HTTPS 配置要与浏览器实际访问地址一致，
包括端口。Chart 的 `/` 探针只检查前端静态服务，登录及业务 API 需要另外验收。

## 参数

| 参数 | 默认值 | 用途 |
| --- | --- | --- |
| `image.repository` | 空，必填 | 镜像仓库及名称 |
| `image.tag` / `image.digest` | 空，至少填一个 | 已发布版本；digest 优先 |
| `imagePullSecrets` | `[]` | 同命名空间中的镜像拉取 Secret 引用 |
| `replicaCount` | `1` | 副本数 |
| `service.type` | `ClusterIP` | 支持 ClusterIP、NodePort |
| `service.port` | `80` | Service 端口 |
| `service.nodePort` | `null` | NodePort 端口；不填时由 Kubernetes 分配 |
| `backend.host` | `ani-governance.ani-system.svc.cluster.local` | Governance HTTP Service 的 DNS 或 IPv4 地址 |
| `backend.resolver` | `kube-dns.kube-system.svc.cluster.local` | Nginx 运行时 DNS 解析器，可使用 DNS Service 名或 IP[:port] |
| `backend.port` | `7788` | Governance HTTP 端口 |
| `backend.ssePort` | `7789` | Governance 专用 `/api/v1/events` 端口 |
| `backend.readTimeoutSeconds` / `backend.sendTimeoutSeconds` | `660` | 代理超时，保留现有长连接行为 |
| `nginx.clientMaxBodySize` | `100m` | 经过 Console 代理的请求体上限 |
| `resources` | 100m/64Mi 请求，256Mi 内存上限 | 前端容器资源配置 |
| `nodeSelector` / `tolerations` / `affinity` | 空 | 调度配置，默认不绑定 node1 |
| `podSecurityContext` / `securityContext` | 见 values | 与已发布镜像兼容的安全配置 |
| `nameOverride` / `fullnameOverride` | 空 | 资源名称覆盖 |

`service.nodePort` 按 Kubernetes 常用范围 30000–32767 校验；若集群另设范围，
调整本 Chart 的 schema 后使用。官方 Nginx 镜像会写缓存及 PID 文件，且监听 80；
启用非 root 或只读根文件系统前，需要先适配镜像。
最终资源名称须以小写字母开头。数字开头的 release 可通过 `fullnameOverride`
指定符合 Service 命名要求的资源名。

## Nginx 与前端配置

Nginx 将精确的 `/api/v1/events` 转给 Governance 专用 SSE 端口，其他 `/api/`
请求按原始 URI 转发给 REST 端口，支持 SSE 与 WebSocket 转发；
其他路径保留 SPA 的 `index.html` 回退。ConfigMap 覆盖镜像内的 `default.conf`，
配置摘要写入 Pod 模板，更新配置会触发滚动更新。

前端 `VITE_*` 常量在镜像构建时由 Vite 固化。Chart 的 backend 配置只控制 Nginx
代理，Pod 环境变量不能改写已经编译的前端地址。镜像应使用同源 API 配置；
S3 预签名直传地址仍由后端提供，并须能从浏览器访问。
参见 [Vite 环境变量说明](https://v6.vite.dev/guide/env-and-mode) 和
[Nginx WebSocket 说明](https://nginx.org/en/docs/http/websocket.html)。

## 打包与离线交付

```bash
helm package charts/ani-boss-console --destination /tmp/ani-boss-console-chart
```

交付 `ani-boss-console-0.1.1.tgz`、现场 values 及匹配的离线镜像。Chart 本身不含镜像，
也不声明外部 Chart 依赖，安装时不需要从公网拉取 Chart。
