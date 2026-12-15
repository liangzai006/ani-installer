# ModelDev 接入

源码使用 `/root/ani-stack/ani-modeldev-service` 的 `658066c04fe19bdefe81f928b6a1a14020bd858c`。服务、Webhook、step、importer 及 CPU/GPU 训练镜像使用 `main-658066c`。训练镜像从上游固定摘要的官方 LlamaFactory 基础镜像构建，并嵌入新版 step；能力报告已按新镜像摘要重新采集。

## 安装流程

沿用 KubeKey 3.1 Module/Task，在 Resource、Model 之后依次完成：

1. 将服务、Webhook、step、CPU/GPU 训练镜像和 KFP 的 driver、launcher 同步到 Harbor 平台项目，向 Resource 登记训练镜像。租户的 importer 和 argoexec 从 KK 的 `privateRegistry` 拉取，使用该仓库返回的实际镜像摘要。
2. 安装共用存储 Chart 的 ModelDev profile，读取结果 ConfigMap。
3. 安装原有 KFP RBAC 和 ModelDev 原生策略，将预先准备的 CPU/GPU 能力报告绑定到 Resource 实际登记的镜像引用。
4. 集群内 Job 编译四套 KFP 模板及材料，然后调用随包的 `register-pipelines.py` 将本次编译的四份 IR 发布到现场 KFP 的 `ani-system` 命名空间。四份全部回读校验成功后，KK 将材料保存到 `modeldev-materials-<摘要>` ConfigMap。
5. 安装 Webhook 及其证书，收集实际授权对象并生成平台与服务配置，最后安装 ModelDev Chart。其前置 Hook 负责建库、账号与 Atlas 迁移，服务证书由 cert-manager 使用 `ani-ca` 签发。

Governance 服务仍在业务流程最后。集群身份在业务安装前读取 Kubernetes `kube-system` Namespace UID，已有注册记录时沿用注册记录。GPU 插件策略使用固定 ServiceAccount 用户名，不读取该 ServiceAccount 或 UID。安装过程不启动训练镜像探测 Job，不创建训练 Run。数据库迁移包含本版新增的 execution_close 和 dataset_prepared_size，Atlas 使用业务库内的迁移记录；运行账号授权由独立的 Atlas 记录管理。

## KFP 登记与重跑

发布以本次编译的 IR 为准，覆盖 MLP、SFT LoRA 两种实现各自的 CPU 和 GPU 流程。脚本按固定名称查找流程，以 `ir-<IR 摘要前 16 位>` 命名版本，并从 KFP 读回内容与本地 IR 比对。发布失败会中止安装。重跑时脚本复用已匹配的流程与版本，补齐缺少的登记。若 IR 内容变化，会在原流程下登记新版本。[发布脚本](modeldev/tools/register-pipelines.py)

平台配置的 Pipeline/Version ID 留空。ModelDev 普通 Ensure 按流程名和版本名解析现场 ID。Gov 的租户开通入口从上游提交 `8f03490d` 起也会执行这一步。版本 `ac7d034` 的 Gov 入口会在 ID 为空时返回 `PIPELINE_NOT_REGISTERED`，即使四套流程已发布。安装期间不会创建训练 Run。

## 配置与存储

任务自动传入集群身份、Harbor 平台项目、Resource 登记结果、RustFS 桶和 Secret 引用。共享工作空间使用 `ani-cephfs`。数据集服务依赖 Hugging Face 和 ModelScope 两个地址，Chart 提供默认值。在线导入时，ModelDev 在租户空间创建导入 Job、凭据和临时 PVC，默认存储类为 `ani-block`。对象存储使用集群内 RustFS Service。见 [Chart values](charts/ani-modeldev/values.yaml)。

## 离线材料

六个 ModelDev 业务镜像由 [原生清单](manifest.example.yaml) 收集；ModelDev 业务契约所需的 digest 与本批镜像对应。已移除旧的 `modeldev-helm-setup` 镜像和 Chart 准备 Job。

`ani/modeldev/` 保存编译和发布工具、策略模板和运行能力报告，`source.json` 记录编译材料的源码版本。编译镜像包含 Fedora 42、Python 3.13、KFP 2.16.0、材料生成器和训练入口源码。原来的 `compiler/kfp-python-2.16.0-amd64.tar.gz` 仅用于构建镜像。

```bash
bash ani/modeldev/compiler/build-image.sh docker.changqingyun.cn/ani/modeldev-compiler:main-658066c-kfp2.16.0 /root/ani-stack/ani-modeldev-service
```

发布该镜像后，原生 Manifest 会在导出时收集它。安装时 Job 从现场仓库拉取编译镜像，使用本次安装的镜像登记结果生成 IR 并完成发布。编译容器使用非 root 用户，安装机不执行 `chroot`。

Chart、发布工具和运行材料仍通过 `kk artifact export` 收集。用于安装配置的 `jq`、`python3`、`python3-yaml` 已在 Ubuntu 22.04/24.04 依赖 ISO 中。
