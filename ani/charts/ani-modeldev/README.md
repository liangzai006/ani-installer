# ANI ModelDev Chart

由 KubeKey 3.1 的 ModelDev Module/Task 安装，源码对齐 CNB `ani-stack/ani-modeldev-service` 的 `ac7d034cb9100e75b2e7bf3cd2ea2ef131e8c34e`，服务、Webhook、step 和 importer 镜像由该提交构建；训练镜像按上游固定的官方基础镜像重新构建，并嵌入新 step，能力报告按新摘要重新采集。完整顺序与材料说明见 [ModelDev 接入说明](../../modeldev-integration.md)。

本 Chart 管理服务、服务端和客户端 Certificate。专用库、账号、凭据和表结构迁移已收进本 Chart，由前置 Hook 复用公共 Atlas 镜像；原独立 `ani-modeldev-schema` Release 不再执行。原任务使用离线材料编译四模板、生成平台与服务配置，最后传入生成的 ConfigMap 引用安装服务。安装不发布 KFP 流程，部署配置的 Pipeline/Version ID 留空。Webhook 和它的证书由相邻的 `ani-modeldev-webhook` Chart 管理。

固定参数保存在 `values.yaml`，不要求另一份外部 ModelDev values。安装任务自动设置集群身份、Harbor 镜像引用、Resource 登记 ID、RustFS 桶和 Secret 引用。训练共享 PVC 使用 `ani-cephfs`；可选数据集导入临时 PVC 默认使用 `ani-block`。

不再创建旧的 setup Job，不依赖 `modeldev-helm-setup` 工具镜像，不在安装时运行训练镜像探测。CPU/GPU 能力报告在材料准备阶段提供，安装时绑定真实登记引用。数据库迁移 SQL 与 `atlas.sum` 内嵌于 `ani-modeldev-service` 业务镜像，由迁移 Job 的 `initContainer: export-migrations` 导出到内存卷 `/work/migrations` 并由公共 `arigaio/atlas` 主容器按上游 `database/atlas.hcl` 渲染实际运行角色后执行（仅用 ConfigMap 保存上游 HCL，实际角色参数通过环境变量传入，不复制业务 SQL）。运行账号权限在建库阶段 `database/access` 中通过 `ALTER DEFAULT PRIVILEGES` 统一授予。全新安装按顺序执行，执行记录位于上游指定的 `atlas_modeldev`。同一迁移序列的重跑和失败续装由 Atlas 处理；旧序列接管按服务上游要求单独准备；新凭据只保存 DSN，重跑、升级保留原密码和数据；安装不创建训练任务，也不要求 GPU 插件 ServiceAccount 已存在。首次使用前手动发布现场四模板；服务在租户 Ensure 时解析实际登记，无需回填 ID 或重启。

数据库 Job 与 Model、Inference、Governance、ACC 共用同一个 `arigaio/atlas` 镜像，这些业务的 SQL 导出到 `/work/migrations`，凭据使用 `ATLAS_DATABASE_URL`，不读取额外生成的 values，也不依赖 KK 建库 Task。
