# ModelDev 接入

源码使用 `/root/ani-stack/ani-modeldev-service` 的 `ac7d034cb9100e75b2e7bf3cd2ea2ef131e8c34e`。服务、Webhook、step、importer 及 CPU/GPU 训练镜像使用 `main-ac7d034`。训练镜像从上游固定摘要的官方 LlamaFactory 基础镜像构建，并嵌入新版 step；能力报告已按新镜像摘要重新采集。

## 安装流程

沿用 KubeKey 3.1 Module/Task，在 Resource、Model 之后依次完成：

1. 通过 KK 原生镜像材料同步服务、Webhook、step、importer、CPU/GPU 训练镜像和 KFP 支持镜像到 Harbor 平台项目，向 Resource 登记训练镜像。
2. 安装共用存储 Chart 的 ModelDev profile，读取结果 ConfigMap；安装 ModelDev Chart，由它的前置 Hook 完成建库、账号和 Atlas 表结构迁移，再创建服务端、客户端 Certificate。原独立 `ani-modeldev-schema` Release 已移除。证书由此前安装的 cert-manager 使用 `ani-ca` 签发。
3. 安装原有 KFP RBAC 和 ModelDev 原生策略，将预先准备的 CPU/GPU 能力报告绑定到 Resource 实际登记的镜像引用。
4. 通过集群内编译 Job 生成四套 KFP 模板及材料。KK 将产物写入原有的 `modeldev-materials-<摘要>` ConfigMap。安装阶段不向 KFP 发布流程，平台配置中的 Pipeline/Version ID 留空；材料内沿用上游参考登记信息，不能当作现场注册结果。
5. 通过独立 Webhook Chart 安装 Webhook、它的 Certificate 和注册资源；收集实际授权对象后生成平台和服务配置，最后安装 ModelDev 服务。

Governance 服务仍在业务流程最后。集群身份在业务安装前读取 Kubernetes `kube-system` Namespace UID，已有注册记录时沿用注册记录。GPU 插件策略使用固定 ServiceAccount 用户名，不读取该 ServiceAccount 或 UID。安装过程不启动训练镜像探测 Job，不创建训练 Run。数据库迁移同步上游 0001–0014，Atlas 使用业务库内的迁移记录；运行账号授权由独立的 Atlas 记录管理。

## 首次使用前发布流程

新版 ModelDev 允许空的 Pipeline/Version ID 启动。首次租户环境 Ensure 会按固定 profile 名称及 `ir-<IR摘要前16位>` 查找现场 KFP 登记，保存实际 ID；ModelDev 本身不会上传、创建流程。未发布时影响的是租户环境开通和训练使用，不阻塞组件安装。

安装完成后，从 ModelDev Deployment 挂载的 `modeldev-materials-<摘要>` ConfigMap 导出现场材料，用随包提供的上游工具提取、发布：

```bash
kubectl -n ani-system get configmap <实际材料ConfigMap名称> -o yaml > /tmp/modeldev-materials.yaml
python3 ani/modeldev/tools/extract-ir.py /tmp/modeldev-materials.yaml /tmp/modeldev-ir
python3 ani/modeldev/tools/register-pipelines.py \
  --endpoint <现场KFP地址> --ca-file <KFP-CA文件> --token-file <管理令牌文件> \
  --ir-dir /tmp/modeldev-ir
```

发布身份需要 `ani-system` 中 `pipelines`、`pipeline_versions` 的 list/create 权限，服务的 `modeldev-control` 仅有读取权限。若通过端口转发访问，增加 `--tls-server-name ani-kfp-entry.kubeflow.svc.cluster.local`。必须使用现场 ConfigMap 中的 IR；替换 Registry 后的 IR 摘要不同，不能直接发布仓库参考件。发布后不必回填配置或重启 ModelDev。

## 配置与存储

固定参数保留在 [Chart values](charts/ani-modeldev/values.yaml)，不维护第二份外部 ModelDev values。任务自动传入集群身份、Harbor 平台项目、Resource 登记结果、RustFS 桶和 Secret 引用。共享工作空间使用 `ani-cephfs`；数据集在线导入仍按既有可选配置启用，临时 PVC 默认使用 `ani-block`，租户身份和导入 Job 由 ModelDev 自身管理。对象存储使用集群内 RustFS Service。

## 离线材料

六个 ModelDev 业务镜像由 [原生清单](manifest.example.yaml) 收集；ModelDev 业务契约所需的 digest 与本批镜像对应。已移除旧的 `modeldev-helm-setup` 镜像和 Chart 准备 Job。

`ani/modeldev/` 保存编译、手动发布工具、策略模板和运行能力报告，`source.json` 记录编译材料的源码版本。编译镜像包含 Fedora 42、Python 3.13、KFP 2.16.0、材料生成器和训练入口源码。原来的 `compiler/kfp-python-2.16.0-amd64.tar.gz` 仅用于构建镜像。

```bash
bash ani/modeldev/compiler/build-image.sh docker.changqingyun.cn/ani/modeldev-compiler:main-ac7d034-kfp2.16.0
```

发布该镜像后，原生 Manifest 会在导出时收集它。安装时 Job 从现场仓库拉取，只接收编译所需的公开配置和镜像登记结果。编译容器使用非 root 用户，安装机不执行 `chroot`。

Chart、发布工具和运行材料仍通过 `kk artifact export` 收集。用于安装配置和手动发布的 `jq`、`python3`、`python3-yaml` 已在 Ubuntu 22.04/24.04 依赖 ISO 中。
