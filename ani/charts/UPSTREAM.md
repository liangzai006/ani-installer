# 第三方 Chart 来源台账

版本与来源取自各目录的 `Chart.yaml`，其中 0.1.0 可能是项目内包装 Chart 版本，不代表上游组件版本。下表记录能在本地明确定位的调整，并非与上游逐文件比较所得的完整差异。所有目录由 `aniassets` 收集，安装时使用本地 Chart。

| Chart | Chart / app 版本 | Chart 声明的来源 | 本地接入或定制证据 |
| --- | --- | --- | --- |
| [cdi](cdi/Chart.yaml) | 0.1.0 / 未注明 | 未注明 | 项目内 Chart，安装 CDI 资源；上游来源和版本需另行核实 |
| [cdi-operator](cdi-operator/Chart.yaml) | 0.1.0 / 未注明 | 未注明 | 项目内 Chart，包含 CDI Operator CRD；上游来源和版本需另行核实 |
| [cert-manager](cert-manager/Chart.yaml) | v1.21.2 / v1.21.2 | https://cert-manager.io | 本地 Chart，与 ANI CA 安装流程配套 |
| [cloudnative-pg](cloudnative-pg/Chart.yaml) | 0.30.0 / 1.31.0 | https://cloudnative-pg.io | 增加 `_images.tpl` 对接 ANI 私有镜像仓库改写，Operator 容器和 `OPERATOR_IMAGE_NAME` 使用同一镜像 |
| [dl-device-plugin](dl-device-plugin/Chart.yaml) | 0.5.0 / 0.5.0 | 登临 dl-k8s v1.0.7 | 镜像 v1.0.0-202611041733，适配 KK 镜像仓库、NFD 厂商标签和宿主驱动，管理 dlrt RuntimeClass |
| [dl-gpu-exporter](ani-observability/charts/dl-gpu-exporter/Chart.yaml) | 0.1.0 / 0.1.0 | 登临 dl-k8s v1.0.7 | 镜像 v1.0.1-202611041733，随 ani-observability 安装，适配 KK 镜像仓库、NFD 厂商标签和宿主驱动。父 Chart 管理 ServiceMonitor 和 GPU 记录规则 |
| [dl-nma](dl-nma/Chart.yaml) | 0.2.0 / 0.2.0 | 登临 dl-k8s v1.0.7 | 镜像 v1.0.0-202611041733，适配 KK 镜像仓库、NFD 厂商标签和宿主驱动，通过 features.d 发布硬件信息 |
| [gateway-helm](gateway-helm/Chart.yaml) | v1.8.3 / v1.8.3 | https://gateway.envoyproxy.io/ | templates/kcn-gatewayclass.yaml；KCN 网络入口另行应用 Gateway API 与 Envoy CRD |
| [harbor](harbor/Chart.yaml) | 1.19.2 / 2.15.2 | https://goharbor.io | templates/ani-certificates.yaml，Secret 复用与内部 TLS 模板调整 |
| [hcu-label-node](hcu-label-node/Chart.yaml) | 3.0.3 / v3.0.3 | [HYGON-AI](https://github.com/HYGON-AI/k8s-hcu-label-node/tree/v3.0.3/deployment/helm/hcu-label-node) | 使用 KK 镜像仓库改写，按 NFD 的海光 PCI 标签调度 |
| [higress](higress/Chart.yaml) | 2.2.4 / 2.2.4 | http://higress.io/ | templates/ani-* 资源；子 Chart 增加 WASM 插件加载 |
| [k8s-hcu-plugin](k8s-hcu-plugin/Chart.yaml) | 3.0.1 / v3.0.1 | [HYGON-AI](https://github.com/HYGON-AI/k8s-hcu-device-plugin/tree/v3.0.1/deployment/helm/k8s-hcu-plugin) | 上游 v3.0.1 的 Chart 与镜像默认仍为 3.0.0，已对齐 3.0.1 并接入 KK 镜像仓库改写 |
| [kata-deploy](kata-deploy/Chart.yaml) | 4.3.1 / 4.3.1 | 未注明 | templates/runtimeclasses.yaml 和现有 RuntimeClass 配置 |
| [kserve](kserve/Chart.yaml) | v0.16.0 / 未注明 | http://github.com/kserve/kserve | 本地配置及镜像入口；升级需核对模板 |
| [kserve-crd](kserve-crd/Chart.yaml) | v0.16.0 / 未注明 | http://github.com/kserve/kserve | CRD Chart，本地模板应与控制器版本同步 |
| [kube-prometheus-stack](kube-prometheus-stack/Chart.yaml) | 85.4.0 / v0.90.1 | https://github.com/prometheus-operator/kube-prometheus | 本地 values 与镜像配置；CRD 子 Chart 的 upgradeJob 默认关闭 |
| [kubeflow-trainer](kubeflow-trainer/Chart.yaml) | 2.1.0 / v2.1.0 | https://github.com/kubeflow/trainer | 本地 values 和 jobset 子 Chart |
| [kubevirt](kubevirt/Chart.yaml) | 0.1.0 / 未注明 | 未注明 | 项目内 Chart 创建 KubeVirt 资源；上游来源需核实 |
| [kubevirt-operator](kubevirt-operator/Chart.yaml) | 0.1.0 / 未注明 | 未注明 | 项目内 Chart 包含 Operator CRD；上游来源需核实 |
| [llmisvc-crd](llmisvc-crd/Chart.yaml) | v0.16.0 / 未注明 | https://kserve.github.io/website/ | templates/gateway-api-inference-extension-v0.3.0.yaml |
| [llmisvc-resources](llmisvc-resources/Chart.yaml) | v0.16.0 / v0.16.0 | https://kserve.github.io/website/ | 本地控制器资源和证书配置 |
| [lws](lws/Chart.yaml) | v0.6.2 / v0.6.2 | 未注明 | templates/crds 下由 Helm 管理的 CRD 与证书配置 |
| [metrics-server](metrics-server/Chart.yaml) | 3.14.0 / 0.9.0 | https://github.com/kubernetes-sigs/metrics-server | 本地证书及采集配置 |
| [milvus](milvus/Chart.yaml) | 5.0.25 / 2.6.21 | https://milvus.io/ | templates/ani-rgw-bucket.yaml、ani-vector-verify.yaml；使用外部对象存储，已移除内置 MinIO 子 Chart |
| [nats](nats/Chart.yaml) | 2.14.6 / 2.14.6 | http://github.com/nats-io/k8s | 本地 values 与认证配置 |
| [notebook-controller](notebook-controller/Chart.yaml) | 0.1.0 / 1.10.0 | 未注明 | 项目内 Chart；版本 0.1.0，应用版本 1.10.0 |
| [opensearch](opensearch/Chart.yaml) | 3.8.0 / 3.8.0 | https://opensearch.org | templates/ani-initialization.yaml、ani-secrets.yaml 和 files 初始化材料 |
| [rustfs](rustfs/Chart.yaml) | 1.0.0 / 1.0.0 | https://rustfs.com | templates/ani-public-ca.yaml、ani-https-verify.yaml 及 TLS 配置 |
| [volcano](volcano/Chart.yaml) | 1.15.2 / 1.15.2 | https://volcano.sh | templates/_ani_scheduler.tpl |
| [volcano-vgpu-device-plugin](volcano-vgpu-device-plugin/Chart.yaml) | 1.13.0 / 1.13.0 | https://github.com/Project-HAMi/volcano-vgpu-device-plugin | templates/runtimeclass.yaml、GFD 子 Chart 和镜像仓库改写，按 GFD 的产品标签调度 |
| [gpu-feature-discovery](volcano-vgpu-device-plugin/charts/gpu-feature-discovery-0.20.2.tgz) | 0.20.2 / 0.20.2 | [NVIDIA 官方 Chart](https://nvidia.github.io/k8s-device-plugin/stable/gpu-feature-discovery-0.20.2.tgz) | 保留原包和官方调度条件，复用 KK 的 NFD。SHA-256 为 `07e7f7b8867924d3e8248f1b8b19bb2b34052126f76563db663e819c62d739c5`。 |

## Fluent Bit 本地依赖

`ani-fluent-bit/Chart.yaml` 声明上游 [Fluent Bit Chart](https://github.com/fluent/helm-charts/tree/main/charts/fluent-bit) 0.58.2，依赖包 `ani-fluent-bit/charts/fluent-bit-0.58.2.tgz` 随包装 Chart 一起收集，是离线 Helm 安装所需材料。SHA-256：`2404614ace4c7dc049b76fd39d13b695f7b66332c38095327ebaa8fc91f0b046`。升级时保留包装 Chart 的入库初始化和现场镜像配置，并同步更新依赖包与校验和。

## 升级方式

1. 根据对应 `Chart.yaml` 的来源和版本取得上游目标版本；未注明来源或项目包装的 Chart 应先核实原始来源和组件版本。
2. 与现有目录逐文件比较，保留表中及实际 diff 中的 ANI 资源、镜像、证书、Secret、CRD 和初始化改动；同步核对子 Chart 与本地 `.tgz`。
3. 检查 `cmd/kk/pkg/aniassets/assets.go` 的材料收集和相应安装入口，运行 `ani/hack/verify-charts.sh`、相关 Chart 渲染及离线材料验证。CRD 更新方式需逐项核对，不能假定 Helm 升级会更新根 `crds/`。

`.helmignore` 仅影响 Helm 读取和打包，不改变 KK `CopyToArtifact` 对材料目录的逐文件复制，也不减少 KK 离线包中的文档。
