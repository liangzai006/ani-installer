# GPU 节点的 containerd NVIDIA runtime

`kk create cluster` 和 `kk add nodes` 用同一份模板生成 `/etc/containerd/config.toml`：`cmd/kk/pkg/container/templates/containerd_config.go`。模板首行是 `version = 2`，并且始终注册 `runc`。

是否再注册 `nvidia`，看当前节点上的 `gpu`。`toHosts` 把 `spec.hosts[].gpu` 带到节点上，与 `nvidia` 大小写不敏感匹配时写入。

匹配时，模板在 `runc` 表之后增加：

```toml
[plugins."io.containerd.grpc.v1.cri".containerd.runtimes.nvidia]
  runtime_type = "io.containerd.runc.v2"
  [plugins."io.containerd.grpc.v1.cri".containerd.runtimes.nvidia.options]
    BinaryName = "/usr/bin/nvidia-container-runtime"
    SystemdCgroup = true
```

`runc` 表只有 `runtime_type = "io.containerd.runc.v2"` 和 `SystemdCgroup = true`。模板不写 `default_runtime_name`，也不写 `runc` 的 `BinaryName`。镜像仓库、认证、数据目录和 sandbox 镜像仍由同一模板的原有字段生成，与是否写入 `nvidia` 无关。

`nvidia` 这个名字与 Volcano device plugin Chart 的 RuntimeClass 一致：`runtimeClassName` 为 `nvidia`，`handler` 为 `nvidia`。NVIDIA 指标导出器的 `runtimeClassName` 也是 `nvidia`。`BinaryName` 指向的程序来自默认 Cluster 配置 `system.debs` 中的 `nvidia-container-toolkit`。
