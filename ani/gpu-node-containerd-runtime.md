# GPU 节点的 containerd runtime 配置

`kk create cluster` 和 `kk add nodes` 用同一份模板生成 `/etc/containerd/config.toml`：`cmd/kk/pkg/container/templates/containerd_config.go`。模板首行是 `version = 2`，并且始终注册 `runc`。

是否追加 GPU runtime，取决于当前节点 `spec.hosts[].gpu` 的配置（大小写不敏感）：

- **`gpu: nvidia`**：在 `runc` 之后注册 `nvidia` runtime（`BinaryName = "/usr/bin/nvidia-container-runtime"`），与 Volcano GPU 插件和 NVIDIA Exporter 的 `runtimeClassName: nvidia` 对齐，依赖 `nvidia-container-toolkit`。
- **`gpu: denglin`**：在 `runc` 之后注册 `dlrt` runtime（`BinaryName = "/usr/local/bin/dlgpu_runtime"`，`SystemdCgroup = true`），与登临设备插件管理的 `RuntimeClass: dlrt` 对齐，依赖 `denglin-container-runtime`。
- **`gpu: hygon`** 或普通 CPU 节点：沿用默认 `runc`，不追加额外 containerd runtime。

`runc` 表只保留 `runtime_type = "io.containerd.runc.v2"` 和 `SystemdCgroup = true`，不修改 `default_runtime_name`。镜像仓库、认证、数据目录和 sandbox 镜像仍由同一模板的原有字段生成。
