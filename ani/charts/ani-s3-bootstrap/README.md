# Model / ModelDev / KFP / Milvus RustFS 初始化

同一 Chart 分别由 Model 准备步骤以 `ani-model-storage`、ModelDev 产物存储步骤以 `ani-modeldev-storage`、KFP 准备步骤以 `ani-kfp-storage`、Milvus 的 RustFS 分支以 `ani-milvus-storage` 安装。初始化为 pre-install/pre-upgrade Hook；在对应业务服务或模板生成之前完成。

- `profile: model`：保留 `ani-models`、专用账号策略和 Console CORS。启用 ModelDev 时同时启用模型桶版本管理。
- `profile: modeldev` 使用按 installationID 命名的 artifacts/input/output 三个桶和两套独立身份，input/output 启用版本管理。在线导入需要父账号可写 input 桶内每次尝试的 `data.json` 和 `result.json`，ModelDev 签发的临时会话只可写本次尝试的两个对象。升级时 Hook 更新同名策略。单独添加 ModelDev 时，同时为已存在的模型桶启用版本管理；模型桶尚未创建则由后续 Model 初始化处理。
- `profile: kfp`：保留固定的 `ani-kfp-control` 桶、同名策略和专用账号，凭据保存到 `kubeflow/ani-kfp-control-s3` 的 `accesskey/secretkey`。沿用原控制桶策略，不创建或修改 ModelDev 业务存储桶。
- `profile: milvus`：保留 `ani-milvus-objects/files`、固定服务账号 `ani-milvus-app`、原目录策略和桶内的 `ani-installer/owner.json` 标记。密码沿用原 HMAC-SHA256 的前40个十六进制字符，使用现有工具镜像的SHA工具计算，结果与原算法一致。已有 `ani-milvus-rustfs` Secret 的 `AWS_ACCESS_KEY_ID/AWS_SECRET_ACCESS_KEY`、归属标签及额外字段均保留；桶创建后标记上传中断时，下次 Hook 补写缺失标记，再使用同一派生凭据继续账号/Secret 初始化，已有标记不覆盖。RGW 分支不调用本 profile，由 `ani-ceph-rgw` Chart 准备共享服务、Milvus Chart 创建 OBC，凭据仍由 Rook 生成。

Model、ModelDev 和 KFP 的凭据先保存再创建 IAM 用户；重跑复用既有 `ani-model-minio`、`ani-modeldev-artifacts`、`ani-modeldev-storage` 或 `ani-kfp-control-s3`，不轮换密码。原生调用入口只负责把旧工作目录已有凭据、Model 初始化记录交接到对应 Secret，并读取 Hook 生成的 ModelDev 公开存储信息供原编译流程使用。原工作目录文件保留。

Model 原初始化记录保存为 `ani-model-minio` 的 `ani.io/model-s3-bootstrap` 注解。已有 Model Release 的环境即使丢失旧工作目录，也按现存专用 Secret 完成交接；新装时没有对应记录的既有 Model 桶/账号/策略仍不自动接管。新 Hook 先保存记录，账号创建后、策略绑定前中断也能复用同一凭据续跑。ModelDev 公开结果保存在同名 `ani-modeldev-storage` ConfigMap，凭据不写入此 ConfigMap。

Hook 复用原生离线 nats-box 镜像，并从原生清单中的 `rustfs/rc:v0.1.36` 镜像复制客户端到临时卷。管理员凭据及工作文件只存放在内存卷，通过 RustFS 内部 HTTPS Service 访问，不使用节点 port-forward 或 hostPath，也不创建自定义工具镜像。成功清理 Job、脚本及临时权限，失败保留供查看；桶、凭据、公开结果和已有对象保留。
