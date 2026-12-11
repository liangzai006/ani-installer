# ANI Installer

ANI Installer 基于 KubeKey v3 定制，使用原生集群创建、Registry、离线材料和 Module / Task 流程安装 ANI 平台。

## 文档

- [安装与离线材料](ani/README.md)
- [组件与安装归属](ani/COMPONENTS.md)
- [Web 安装器](ani/WEB-INSTALLER.md)
- [第三方 Chart 来源与升级](ani/charts/UPSTREAM.md)
- [KubeKey 上游说明归档](docs/upstream-kubekey/README.md)

## 目录

- `cmd/kk/`：KubeKey 命令、安装流程和 ANI 组件任务。
- `ani/charts/`：ANI 与第三方 Chart；由安装器直接读取并随离线材料收集。
- `ani/manifest.example.yaml`：原生离线材料清单示例。
- `ani/hack/`：Chart 校验和维护工具。
- `docs/`：项目及 KubeKey 文档。

## 构建与校验

需要 Go、Helm 和 ShellCheck：

```bash
make kk
ani/hack/verify-charts.sh
CGO_ENABLED=0 go build -tags 'exclude_graphdriver_devicemapper exclude_graphdriver_btrfs containers_image_openpgp' ./...
```

离线包导出和部署配置参见[安装说明](ani/README.md)。本项目保留上游 KubeSphere/KubeKey 的 [LICENSE](LICENSE)。
