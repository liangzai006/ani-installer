# Web 安装入口

第一版在原有 KK 上增加 `kk web`，使用 Ant Design。页面和依赖内嵌在 KK 二进制中，安装现场不需要 Node.js、CDN 或独立 Web 服务。

在实际安装机上启动，工作目录使用原来的 KK 安装目录：

```bash
./kk web --work-dir /path/to/ani-install
```

默认监听 `127.0.0.1:8080`，打开地址直接进入集群概览，没有访问令牌或登录页。远程浏览器可通过 SSH 转发访问本机端口；如需修改监听地址，使用 `--listen`。安装代码运行在启动 Web 的机器上，`--work-dir` 是该机器的本地目录。

进入页面时读取 KK 原生输出的 `kubekey/config-*` 和本机 kubeconfig 的当前 Context，只读查询 Kubernetes 节点。没有配置时显示新建入口；已有配置但连接失败时保留管理入口并显示原因。可用原生格式的 `--kubeconfig /path/to/config` 明确指定需要管理的集群，不扫描其他网络地址。

## 使用流程

1. 首页先读取集群信息。没有集群时点击新建；已有集群时进入管理，查看节点状态、版本、CPU 和内存容量。
2. 新建时添加节点，填写 SSH 信息、内网地址、角色和可选 GPU 类型；批量添加支持 `192.168.102.100-120`、`192.168.102.100-192.168.102.120`、单个 IP 或主机名，用换行、空格或逗号分隔。IP 范围补齐后复用 KK 原有 `GetAvailableIPRange` 展开。统一设置 SSH；勾选角色后，范围留空表示本次全部节点，也可填写 `ani-[1:3]` 或简写 `[1:3]`（按当前前缀补齐），预览后一次加入。批量输入支持 `ani-[3:]` 或 `[3:]`，Web 按本次最后一个节点编号补齐上界，再将闭区间表达式写入 `roleGroups`。角色范围沿用原生 KK 的名称编号规则，包含两端，不是数组切片。也可导入原生 Cluster YAML。
3. 填写 KCN 网卡、网段和存储信息。Ceph 仍使用原生存储选择参数，设备路径写入原生 `spec.storage.ceph.nodes`。
4. 填写 Registry 和需要对外开放的服务地址；内部 Service 地址、Chart 默认参数不在 Web 中另存一套。
5. 在安装选项中点击“选择离线包”，浏览 Web 运行机器上的目录并手动选中文件，确认后回填绝对路径。选择窗口从工作目录开始，支持进入目录、返回上级或输入目录路径；不会自动搜索或选中离线包。点击“确认配置”查看完整 Cluster YAML；可返回修改，确认后点击“确认并开始安装”。
6. 确认开始后，在创建集群流程中查看安装进度、日志，或从失败的步骤继续安装。

新建集群统一展示八个主阶段：

1. 配置准备：收集节点信息，初始化配置。
2. 环境准备：调用原生 `kk init os` 安装节点依赖。
3. 初始化仓库：调用原生 `kk init registry` 初始化私有仓库；使用已有仓库时跳过。
4. 推送镜像：将已解包的离线镜像推送到私有仓库。
5. 安装集群：创建 Kubernetes、加入节点。
6. 网络与存储：安装网络和存储。
7. 基础组件与业务服务：执行原有组件安装流程。
8. 安装收尾：执行收尾，保存安装结果。

第一阶段包含节点信息、网络配置、存储配置、仓库配置、服务入口、安装材料六个配置页签。支持表单与完整 Cluster YAML 切换，两种编辑方式使用同一份配置。确认后按原生顺序执行后续阶段，通过解析原生 KK 模块日志行驱动阶段进度，不侵入 KK 核心流水线与组件顺序。

执行页面横向列出八个阶段的状态、说明和已完成阶段数；空间不足时可以在阶段区域左右滚动，并提供统一的安装日志入口。页面不单列业务组件内部初始化，也不按时间推算百分比。节点编辑、YAML 编辑和执行状态分别组织为前端组件，沿用现有 Ant Design，不引入 KK4 的 Schema、Inventory 或 Playbook 执行体系。

集群管理优先使用与 API 入口对应的原生安装配置或成功任务快照；配置缺失时，可手动导入原生 Cluster YAML。节点扩容在完整配置中补充新节点，调用原生 `kk add nodes`；离线模式传入 `-a <artifact> --with-packages`，在线模式不传。新建草稿与管理草稿分别保存在 `.kk-web/` 中互不覆盖。

表单和 YAML 使用同一个文档；YAML 编辑器可处理没有单独表单的原生字段。导入和保存保留原文，表单修改保留其他字段。导出文件包含节点认证信息。

完整安装直接调用当前 `kk` 二进制的原生子命令：

```text
Web 请求 → 执行 kk init os -f <snapshot>/cluster.yaml -a <artifact>
         → 按需执行 kk init registry -f <snapshot>/cluster.yaml
         → 执行 kk artifact images push -f <snapshot>/cluster.yaml --images-dir <kk目录>/kubekey/images
         → 执行 kk create cluster -f <snapshot>/cluster.yaml --with-local-storage=<ceph|local> -y
```

初始化 Registry 的单独入口也先执行 `kk init os`；单独的镜像导入入口仍可指定离线包。依赖已由前置步骤安装，后续步骤使用已解包的材料。Web 仅作为本地控制面，不改动原生 KK 流水线、日志或组件安装代码；除 `cmd/kk/cmd/root.go` 注册 `kk web` 外，其余代码集中在 `cmd/kk/cmd/web/` 与 `cmd/kk/pkg/webui/`。

镜像导入、节点依赖、网络、存储、业务安装、Governance 收尾均由原生 KK CLI 执行。重试使用原任务保存的 `cluster.yaml` 快照，跳过前面连续成功的步骤，从失败或中断步骤继续；该步骤内部的续装行为由原有 KK 和 Helm 负责。

## 代码与运行文件

| 位置 | 职责 |
| --- | --- |
| `cmd/kk/cmd/web/web.go` | Cobra 入口、监听地址、工作目录、启动与退出 |
| `cmd/kk/pkg/webui/server.go` | 页面及配置、任务、日志 HTTP 接口 |
| `cmd/kk/pkg/webui/config.go` | 复用原生模板生成空节点草稿，原文保存 Cluster YAML |
| `cmd/kk/pkg/webui/cluster.go` | 读取当前 kubeconfig、查询节点，关联原生安装配置 |
| `cmd/kk/pkg/webui/tasks.go` | 组装原生 KK CLI 子命令参数、进程组管理与日志落盘 |
| `cmd/kk/pkg/webui/stages.go` | 定义八个主阶段，解析原生 KK 日志模块标记记录进度 |
| `cmd/kk/pkg/webui/frontend/` | React / Ant Design 页面及锁定的构建依赖 |
| `cmd/kk/pkg/webui/frontend/src/nodes.jsx` | 节点信息和 SSH 认证编辑 |
| `cmd/kk/pkg/webui/frontend/src/config-editor.jsx` | 共用原生 Cluster YAML 编辑器 |
| `cmd/kk/pkg/webui/frontend/src/tasks.jsx` | 执行状态和安装阶段列表 |
| `cmd/kk/pkg/webui/static/` | 编译后的内嵌静态资源 |

子进程的 `stdout` 与 `stderr` 统一写入 `.kk-web/tasks/<任务 ID>/output.log`，并同步按行解析 `[ModuleName]` 推进安装阶段状态。工作目录通过子进程 `cmd.Dir` 设为 `--work-dir`，不修改主进程目录，也不改动 KK 原有业务 Chart、Hook 或核心代码。

草稿、选项、任务配置快照及日志保存在工作目录的 `.kk-web/`，已被 Git 忽略。目录权限为 `0700`，配置、日志和任务文件为 `0600`。同一目录的 Web 安装任务串行执行。失败重试读取原任务的配置快照；当前表单的修改不影响旧任务。

关闭浏览器不会结束安装。在任务页点击停止，或关闭 KK Web，会向当前子进程组发送 `SIGTERM`（超时后兜底终止），等待子进程退出后释放任务锁，不清理已安装的资源。重启 Web 后保留历史记录，未完成的任务显示中断，不会自动执行。

## 构建

只修改 Go 时沿用原项目 KK 构建目标。修改页面后，先在 `cmd/kk/pkg/webui/frontend` 执行：

```bash
npm ci
npm run build
```

随后重新编译 KK；现场直接使用编译好的二进制。无需重构业务镜像或离线包。

此版本提供节点扩容；节点删除、集群删除、升级和离线包构建仍使用原 CLI。

现有离线包是否与业务镜像清单匹配，继续以 [ANI 安装说明](README.md) 为准；增加 Web 入口不改变此前离线包的内容。
