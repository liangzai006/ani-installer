# ANI ModelDev Chart

由 KubeKey 3.1 的 ModelDev Module/Task 安装。主服务和 Webhook 基于 CNB `ani-stack/ani-modeldev-service` 的 `601df5400596d583ff4cb0638edd7cbecea00ada`，与原生准入策略一起读取租户 Namespace 的 `ani.io/resource-tenant-id`。KK 将现场 Harbor 中同一份 `images.service` 摘要传给迁移 Job 和 Deployment。step、importer、训练镜像及编译材料沿用 `658066c` 批次。完整顺序与材料说明见 [ModelDev 接入说明](../../modeldev-integration.md)。

本 Chart 管理服务、服务端和客户端 Certificate。专用库、账号、凭据和表结构迁移已收进本 Chart，由前置 Hook 复用公共 Atlas 镜像；原独立 `ani-modeldev-schema` Release 不再执行。KK 在安装本 Chart 前，由同一个 Job 编译并发布四套 KFP 模板。发布脚本会校验 KFP 中的版本，重跑时复用与本次 IR 匹配的登记。KK 随后生成平台与服务配置，将 ConfigMap 引用传入 Chart。部署配置的 Pipeline/Version ID 留空。Webhook 和它的证书由相邻的 `ani-modeldev-webhook` Chart 管理。

固定参数保存在 `values.yaml`。安装任务传入集群身份、Harbor 镜像引用、Resource 登记 ID、RustFS 桶和 Secret 引用。默认配置两个数据源地址，ModelDev 据此注册数据集接口，包括列表查询。用户发起在线导入时，ModelDev 在租户空间创建 importer Job 和临时 PVC，PVC 默认使用 `ani-block`。训练共享 PVC 使用 `ani-cephfs`。

不再创建旧的 setup Job，不依赖 `modeldev-helm-setup` 工具镜像，不在安装时运行训练镜像探测。CPU/GPU 能力报告在材料准备阶段提供，安装时绑定真实登记引用。数据库迁移 Job 通过 `ani-modeldev-service export-migrations /work` 导出 `/work/atlas.hcl` 和 `/work/migrations/`。公共 Atlas 容器校验 SQL 和 `atlas.sum`，再按镜像提供的配置和 Hook 注入的角色执行迁移。运行账号权限在建库阶段 `database/access` 中通过 `ALTER DEFAULT PRIVILEGES` 统一授予。全新安装按顺序执行，执行记录位于上游指定的 `atlas_modeldev`。同一迁移序列的重跑和失败续装由 Atlas 处理；旧序列接管按服务上游要求单独准备；新凭据只保存 DSN，重跑、升级保留原密码和数据；安装不创建训练任务，也不要求 GPU 插件 ServiceAccount 已存在。服务在租户环境开通时解析现场 KFP 登记。

数据库 Job 与 Model、Inference、Governance、ACC 共用同一个 `arigaio/atlas` 镜像，凭据使用 `ATLAS_DATABASE_URL`，不读取额外生成的 values，也不依赖 KK 建库 Task。
