# ANI Knowledge Base

KB 使用 KK3.1 原生安装流程，在 Inference 之后、Governance 之前安装。前面的证书阶段先安装 cert-manager 并准备 `ani-ca`。

现有 `PrepareKBStorage` 任务安装 `ani-s3-bootstrap` 的 `kb` profile；现有 `InstallKB` 任务安装本 Chart。桶、IAM 策略、运行凭据、数据库准备和迁移由对应 Chart 的 Hook 完成，不另加初始化 Task。

## 配置

内部 Service 地址和端口保留在 Chart。默认向量模型为 `qwen3-embedding-0.6b`，由本 Chart 的 `embeddingModel` 同时提供给 KB 与 RAG。推理服务版本 UUID 默认留空，由业务请求提供，不作为安装前提。

现场 Registry 通过原有 Config 的 `spec.registry.privateRegistry` 和 `namespaceRewrite` 传入 Helm；桶的 CORS 入口取 `spec.ani.public.consoleURL`。安装任务不读取、生成独立 values 文件，也不通过 values 传递明文密码。

上传关闭参数由 `spec.ani.kb.uploadClose` 传入本 Chart 的 `uploadClose`：`legacyMaxTTLSeconds` 是历史签名有效期上限，`maxRequestDurationSeconds` 是已发起 PUT 的最长请求时限，`maxRequestDurationVerified` 表示该时限已在部署环境验证。三个缺省值保留为 `0`、`0`、`false`；只有现场已确认这些条件后才填写实际值。缺省不影响首次安装，有上传记录的租户关闭仍受 KB 原有上传静默条件约束。

## mTLS

- KB → Inference：`ani-kb-inference-tls` 只包含 `ani-kb.ani.internal` 这一项 DNS SAN，用于调用 Inference 的内部端点解析接口。
- Gov → KB：本 Chart 创建 `ani-kb-grpc-server-tls`，服务端 DNS SAN 为 `ani-kb.ani.internal`；Governance 复用自己的 `governance-client-tls`，其唯一 DNS SAN 为 `ani-governance`。
- 两份 KB 证书由 cert-manager 的 `ani-ca` 签发。KB 读取 `KB_GRPC_TLS_CA_FILE`、`KB_GRPC_TLS_CERT_FILE`、`KB_GRPC_TLS_KEY_FILE`；Gov 读取 `KB_SERVICE_GRPC_ADDR`、`KB_SERVICE_GRPC_CA_FILE`、`KB_SERVICE_GRPC_CERT_FILE`、`KB_SERVICE_GRPC_KEY_FILE`、`KB_SERVICE_GRPC_SERVER_NAME`。
- 保留现有 NetworkPolicy，限制 KB gRPC 入站来源为 Governance。

## 数据库和对象存储

专属数据库为 `ani_kb`。Hook 权重顺序为 `-40` DSN Secret、`-30` 数据库准备、`-20` 运行凭据、`-10` 业务迁移。DSN Secret 已存在时复用，不轮换密码。

业务迁移从 KB 镜像的 `/app/migrations/` 复制，Atlas 使用 `atlas_kb` 记录并按线性顺序执行。当前上游 `3c23588` 包含原 `001`–`017` 和两份时间戳迁移；不得把业务 SQL 复制成另一套 ConfigMap 材料。

RustFS 桶为 `ani-kb-docs`，账号凭据存于 `ani-kb-rustfs`。原存储 Hook 创建或更新同名最小权限策略，续装复用账号和密码，不开启桶版本功能。

内部访问使用 `ani-rustfs-svc.ani-platform.svc.cluster.local:9000`；签名 Host 使用 `ani-rustfs-svc.ani-platform:9000`，与 Console `/api/rustfs/` 代理一致。RustFS 证书覆盖该短域名，供 RAG 直接访问签名 URL。

## 镜像

KB 基于主干提交 `3c235887275267bfc7f15d0e9c68a91b85631fe9` 加上本地 `/readyz` 状态码修复构建，使用 `main-3c23588-readyz-20261210-2019`：核心组件就绪返回 HTTP 200，未就绪返回 HTTP 503。KB 镜像仍包含 19 份业务迁移及其 `atlas.sum`。RAG 沿用同一主干提交构建的 `main-3c23588`。Governance 使用包含主干 mTLS 支持和既有本地卷功能的 `merge-9f90e89e-atlas`。镜像已推送到原有源仓库，Chart 与 `ani/manifest.example.yaml` 引用一致；尚未重新导出离线包或部署集群。
