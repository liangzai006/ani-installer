const base = "/api/v1";

// ApiError keeps the backend's error code and the field list from
// POST /config/validate so callers can point at the offending input.
export class ApiError extends Error {
  constructor(status, code, fields, reason) {
    super(code || `HTTP ${status}`);
    this.status = status;
    this.code = code || "";
    this.fields = fields || [];
    this.reason = reason || "";
  }
}

async function request(method, path, body, signal) {
  const init = { method, headers: {}, signal };
  if (body !== undefined) {
    init.headers["Content-Type"] = "application/json";
    init.body = JSON.stringify(body);
  }
  const response = await fetch(base + path, init);
  const text = await response.text();
  let payload = null;
  if (text) {
    try {
      payload = JSON.parse(text);
    } catch {
      payload = null;
    }
  }
  if (!response.ok) {
    throw new ApiError(
      response.status,
      payload?.error,
      payload?.fields,
      payload?.reason,
    );
  }
  return payload;
}

export const api = {
  bootstrap: () => request("GET", "/bootstrap"),
  files: (directory) =>
    request("GET", `/files?directory=${encodeURIComponent(directory || "")}`),
  parseAddresses: (addresses) => request("POST", "/nodes/parse", { addresses }),
  storageDisks: (hosts, signal) => request("POST", "/storage/disks", { hosts }, signal),
  networkInterfaces: (hosts, signal) => request("POST", "/network/interfaces", { hosts }, signal),
  getConfig: () => request("GET", "/config"),
  putConfig: (draft) => request("PUT", "/config", draft),
  validate: (draft) => request("POST", "/config/validate", draft),
  startRun: () => request("POST", "/runs"),
  getRun: (id) => request("GET", `/runs/${encodeURIComponent(id)}`),
  resume: (id) => request("POST", `/runs/${encodeURIComponent(id)}/resume`),
  retry: (id, step) =>
    request(
      "POST",
      `/runs/${encodeURIComponent(id)}/steps/${encodeURIComponent(step)}/retry`,
    ),
  stop: (id) => request("POST", `/runs/${encodeURIComponent(id)}/stop`),
  logs: (id, step, offset) =>
    request(
      "GET",
      `/runs/${encodeURIComponent(id)}/steps/${encodeURIComponent(step)}/logs?offset=${offset || 0}`,
    ),
};

// Validation codes are stable; the backend returns one field at a time but the
// payload is an array so it can carry more later.
const messages = {
  invalid_yaml: "YAML 无法解析，请检查语法",
  invalid_hosts: "节点名称不能为空且不能重复",
  nodes_required: "至少需要一个节点，并指定控制面节点",
  etcd_required: "使用 KubeKey 管理 etcd 时必须指定 etcd 节点",
  registry_node_required: "请为镜像仓库节点分配 registry 角色",
  invalid_role_host: "角色中引用了未定义的节点名称",
  artifact_required: "请选择安装机上的离线包",
  artifact_unavailable: "离线包无法读取，请确认路径与权限",
};

export function fieldMessage(field) {
  return messages[field.code] || field.code;
}

const errors = {
  network_probe_failed: "读取第一台节点网卡失败，请检查 SSH 凭据和 ip 命令",
  invalid_addresses: "节点地址无效",
  directory_unavailable: "目录无法读取",
  workdir_locked: "工作目录正忙：已有安装在执行",
  topology_locked: "已开始安装，核心拓扑不能再修改",
  run_exists: "该工作目录已存在安装记录",
  run_not_found: "找不到该安装记录",
  run_not_resumable: "当前状态不支持续装",
  step_not_retryable: "该步骤暂不可单独重试",
  resume_blocked: "无法确认远端状态或该步骤不可安全重试，已阻止续装",
  invalid_step: "步骤编号无法识别",
  invalid_offset: "日志偏移无效",
  worker_not_running: "没有正在执行的安装",
  artifact_unavailable: "离线包无法读取",
  invalid_config: "配置校验未通过",
  config_unavailable: "读取配置失败",
  state_unavailable: "读取安装状态失败",
  worker_unavailable: "无法开始安装",
  worker_failed: "安装执行失败",
  stage_failed: "阶段执行失败",
  interrupted: "安装被中断",
  configuration_invalid: "配置无效",
};

export function errorMessage(error) {
  if (!error?.code) return error?.message || "请求失败";
  const base = errors[error.code] || error.code;
  return error.reason ? `${base}（${error.reason}）` : base;
}

const scaleRunPath = (id) => "/scale-out/runs/" + encodeURIComponent(id);

Object.assign(api, {
  clusterStatus: () => request("GET", "/cluster/status"),
  saveScaleOutBaseline: (payload) => request("POST", "/scale-out/baseline", payload),
  validateScaleOut: (payload) => request("POST", "/scale-out/validate", payload),
  startScaleOut: (payload) => request("POST", "/scale-out/runs", payload),
  getScaleOutRun: (id) => request("GET", scaleRunPath(id)),
  resumeScaleOut: (id) => request("POST", scaleRunPath(id) + "/resume"),
  stopScaleOut: (id) => request("POST", scaleRunPath(id) + "/stop"),
  scaleOutLogs: (id, step, offset, signal) => request("GET",
    scaleRunPath(id) + "/steps/" + encodeURIComponent(step) + "/logs?offset=" + (offset || 0), undefined, signal),
  scaleOutEvents: (id) => new EventSource(base + scaleRunPath(id) + "/events"),
});

Object.assign(messages, {
  scale_identity: "集群名称、UID 或 Kubernetes 版本与基线不一致",
  scale_inventory: "存量节点、角色或内网地址与集群不一致，请核对基线",
  scale_duplicate: "节点名或 IP 无效，或与已有节点重复",
  scale_gpu: "请选择支持的加速卡类型",
  scale_roles: "新增节点仅支持 Worker、Control Plane 和 Etcd，GPU 需要 Kubernetes 节点",
  scale_labels: "节点标签无效，请通过角色选项指定节点角色",
  scale_etcd_external: "当前集群未使用 KubeKey 管理 Etcd",
  scale_even_etcd: "新增 Etcd 后的成员总数必须为奇数",
  scale_ceph_changed: "基线存储与线上 Ceph 不一致，禁止删除或替换存量盘",
  scale_ceph: "仅可追加未纳管的整盘，请核对存量拓扑、节点和设备路径",
  scale_empty: "请至少新增一台节点或一块 Ceph 裸盘",
});
Object.assign(errors, {
  scale_identity: messages.scale_identity,
  scale_locked: "执行阶段已经开始，请从上次失败的步骤继续扩容",
  scale_baseline: "请先导入与当前集群一致的 cluster.yaml",
  scale_resume: "无法续跑，请核对原始请求、集群身份及离线材料",
  scale_inactive: "当前没有可停止的扩容任务",
  scale_failed: "扩容执行失败，请查看步骤日志",
});

const deleteRunPath = (id) => "/delete-node/runs/" + encodeURIComponent(id);

Object.assign(api, {
  validateDeleteNode: (payload) => request("POST", "/delete-node/validate", payload),
  startDeleteNode: (payload) => request("POST", "/delete-node/runs", payload),
  getDeleteNodeRun: (id) => request("GET", deleteRunPath(id)),
  resumeDeleteNode: (id) => request("POST", deleteRunPath(id) + "/resume"),
  stopDeleteNode: (id) => request("POST", deleteRunPath(id) + "/stop"),
  deleteNodeLogs: (id, step, offset, signal) => request("GET",
    deleteRunPath(id) + "/steps/" + encodeURIComponent(step) + "/logs?offset=" + offset, undefined, signal),
  deleteNodeEvents: (id) => new EventSource(base + deleteRunPath(id) + "/events"),
});

Object.assign(errors, {
  delete_role_forbidden: "仅可删除纯 Worker，不能删除控制面、etcd 或镜像仓库节点",
  delete_ceph_in_use: "集群启用了 Ceph 自动存储纳管，禁止删除",
  delete_ceph_mon: "该节点运行着 Ceph MON，禁止删除",
  delete_ceph_min_nodes: "移除后的存储节点数不能满足 Ceph 存储池的最大副本数",
  delete_ceph_capacity: "移除后的 Ceph 容量不足或预计利用率达到 80%，禁止删除",
  delete_ceph_unhealthy: "Ceph 安全检查未通过，请检查集群就绪状态、FSID、工具箱和 PG 健康状态",
  delete_last_worker: "删除后至少要保留一台就绪且可调度的 Worker",
  delete_baseline: "请先在「扩容节点」中导入原集群的 cluster.yaml",
  delete_identity: "集群不可达或集群身份已变更，请刷新集群状态",
  delete_inventory: "节点身份或拓扑与基线不一致，请核对后重试",
  delete_pods: "无法统计该节点上的业务 Pod，请检查集群访问权限",
  delete_locked: "已有未完成的删除任务，请从原任务继续删除",
  delete_resume: "无法续跑，请核对删除记录和原集群基线",
  delete_inactive: "当前没有可停止的删除任务",
  delete_failed: "删除节点失败，请查看步骤日志",
});
