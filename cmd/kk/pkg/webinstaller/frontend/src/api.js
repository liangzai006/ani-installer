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
