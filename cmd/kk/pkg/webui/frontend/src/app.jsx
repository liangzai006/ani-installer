import React, { useEffect, useMemo, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import {
  Alert,
  App as AntApp,
  AutoComplete,
  Button,
  Card,
  ConfigProvider,
  Empty,
  Form,
  Input,
  InputNumber,
  Modal,
  Segmented,
  Select,
  Space,
  Spin,
  Steps,
  Switch,
  Table,
  Tabs,
  Tag,
  Tooltip,
  Typography,
  Upload,
} from "antd";
import {
  ApartmentOutlined,
  ArrowLeftOutlined,
  ArrowRightOutlined,
  CloudServerOutlined,
  CodeOutlined,
  CopyOutlined,
  DeleteOutlined,
  DownloadOutlined,
  EditOutlined,
  FileTextOutlined,
  FolderOpenOutlined,
  PlusOutlined,
  ReloadOutlined,
  SaveOutlined,
  SettingOutlined,
  StopOutlined,
  UploadOutlined,
} from "@ant-design/icons";
import zhCN from "antd/locale/zh_CN";
import { parseDocument } from "yaml";
import "antd/dist/reset.css";
import "./style.css";
import { ClusterHome, ClusterManagement } from "./clusters.jsx";
import { NodeEditor, nodeConfig, roleNodeNames, roles } from "./nodes.jsx";
import { BatchNodeEditor } from "./nodes-batch.jsx";
import { ArtifactPicker } from "./artifact-picker.jsx";
import { InstallationProgress, Status, operationNames } from "./tasks.jsx";
import { NativeConfigEditor } from "./config-editor.jsx";
import { Field, Section, StringArrayInput as NetworkArrayInput } from "./config-fields.jsx";
import {
  ANIConfiguration, ClusterInformation, configGroups, ControlPlaneConfiguration,
  DNSConfiguration, EtcdConfiguration, KubernetesConfiguration, NetworkConfiguration,
  RegistryConfiguration, StorageConfiguration, SystemConfiguration,
} from "./config-groups.jsx";

const { Text, Title } = Typography;
const get = (o, path, fallback = "") =>
  path.reduce((v, k) => v?.[k], o) ?? fallback;
const diskSize = (bytes) => bytes >= 2 ** 40
  ? `${(bytes / 2 ** 40).toFixed(1)} TiB`
  : `${(bytes / 2 ** 30).toFixed(1)} GiB`;
const accessEndpoints = [
  ["spec.ani.public.consoleURL", "http", 30081, ""],
  ["spec.ani.public.bossURL", "http", 30082, ""],
  ["spec.ani.public.sessionWebSocketURL", "ws", 30083, "/api/v1/realtime"],
  ["spec.ani.public.harborURL", "https", 30003, ""],
  ["spec.ani.inference.gateway.publicBaseURL", "http", 30080, ""],
];
const time = (value) =>
  value ? new Date(value).toLocaleString("zh-CN", { hour12: false }) : "—";

async function api(path, options = {}) {
  const response = await fetch("/api/" + path, {
    ...options,
    headers: { "Content-Type": "application/json", ...options.headers },
    credentials: "same-origin",
  });
  const result = await response.json();
  if (!response.ok) {
    const error = new Error(result.error || "请求失败");
    error.status = response.status;
    throw error;
  }
  return result;
}
function download(name, content) {
  const url = URL.createObjectURL(
    new Blob([content], { type: "text/yaml;charset=utf-8" }),
  );
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  URL.revokeObjectURL(url);
}

function RegistryAddressInput({ value, onChange }) {
  const [text, setText] = useState(value);
  const previous = useRef(value);
  useEffect(() => {
    setText(value);
    if (value) previous.current = value;
  }, [value]);
  return (
    <Input
      aria-label="spec.registry.privateRegistry"
      value={text}
      onChange={(event) => setText(event.target.value)}
      onBlur={() => {
        onChange(text, previous.current);
        if (text) previous.current = text;
      }}
    />
  );
}

function Installer() {
  const { message, modal } = AntApp.useApp();
  const [loaded, setLoaded] = useState(false),
    [boot, setBoot] = useState({});
  const [yaml, setYAML] = useState(""),
    [options, setOptions] = useState({
      offline: true,
      storage: "ceph",
      initializeRegistry: true,
    });
  const [dirty, setDirty] = useState(false),
    [saving, setSaving] = useState(false),
    [page, setPage] = useState("clusters"),
    [step, setStep] = useState(0),
    [configView, setConfigView] = useState("form");
  const [nodeOpen, setNodeOpen] = useState(false),
    [batchNodeOpen, setBatchNodeOpen] = useState(false),
    [editNode, setEditNode] = useState(null),
    [copyNode, setCopyNode] = useState(null),
    [yamlOpen, setYAMLOpen] = useState(false);
  const [review, setReview] = useState(null),
    [starting, setStarting] = useState(false),
    [tasks, setTasks] = useState([]),
    [selected, setSelected] = useState(null);
  const [artifactPickerOpen, setArtifactPickerOpen] = useState(false);
  const [task, setTask] = useState(null),
    [log, setLog] = useState(""),
    [search, setSearch] = useState(""),
    [autoScroll, setAutoScroll] = useState(true),
    [connectionError, setConnectionError] = useState("");
  const [cluster, setCluster] = useState(null);
  const [clusterLoading, setClusterLoading] = useState(false);
  const [nicState, setNicState] = useState({
    loading: false,
    items: [],
    errors: [],
    node: "",
    key: "",
  });
  const autoMTU = useRef(null);
  const previousAccessHost = useRef("");
  const [diskState, setDiskState] = useState({ loading: false, nodes: [], key: "" });
  const [mode, setMode] = useState("create");
  const activeGroup = configGroups[step].key;
  const createInitialized = useRef(false);
  const createDraft = useRef(null), manageDraft = useRef(null);
  const pageNames = {
    clusters: "集群概览",
    manage: "集群管理",
    config: mode === "manage" ? "集群配置与扩容" : "新建集群",
    progress: mode === "manage" ? "节点扩容" : "新建集群",
  };
  const logRef = useRef(null);
  const doc = useMemo(() => {
    try {
      return parseDocument(yaml);
    } catch {
      return null;
    }
  }, [yaml]);
  const parseError =
    doc?.errors?.[0]?.message || (!doc && yaml ? "配置 YAML 无法解析" : "");
  const config = useMemo(() => {
    try {
      return !parseError && doc ? doc.toJS() || {} : {};
    } catch {
      return {};
    }
  }, [doc, parseError]);
  const spec = config.spec || {},
    hosts = Array.isArray(spec.hosts) ? spec.hosts : [],
    roleGroups = spec.roleGroups || {};
  const hostsProbeKey = useMemo(
    () => {
      const host = hosts[0];
      return host?.address ? [
        host.name || "",
        host.address,
        host.internalAddress || "",
        host.port || 22,
        host.user || "",
        host.password ? "p" : "",
        host.privateKeyPath || "",
        host.privateKey ? "k" : "",
      ].join(":") : "";
    },
    [hosts],
  );
  const disksProbeKey = useMemo(
    () => hosts.some((host) => host.address)
      ? JSON.stringify(hosts.map(({ name, address, port, user, password, privateKeyPath, privateKey }) =>
          ({ name, address, port, user, password, privateKeyPath, privateKey })))
      : "",
    [hosts],
  );
  const cephNodes = get(config, ["spec", "storage", "ceph", "nodes"], []);
  const formError =
    (spec.hosts !== undefined &&
      (!Array.isArray(spec.hosts) || spec.hosts.some((host) => !host || typeof host !== "object")))
      ? "节点信息必须是对象数组"
      : typeof roleGroups !== "object" || Array.isArray(roleGroups) ||
          Object.values(roleGroups).some((names) => !Array.isArray(names) || names.some((name) => typeof name !== "string"))
        ? "节点角色必须是字符串数组"
        : !Array.isArray(cephNodes) || cephNodes.some((node) => !node || typeof node !== "object" ||
            (node.devices !== undefined && (!Array.isArray(node.devices) || node.devices.some((device) => typeof device !== "string"))))
          ? "Ceph 节点及数据盘配置格式有误"
          : "";
  const val = (path, fallback = "") => get(config, path.split("."), fallback);
  const accessHost = String(val("spec.controlPlaneEndpoint.address")).trim() || String(hosts[0]?.address || "").trim();
  const patch = (changes) => {
    if (!doc || parseError) {
      message.error("请先修正 YAML 语法");
      return;
    }
    changes.forEach(([path, value]) =>
      doc.setIn(Array.isArray(path) ? path : path.split("."), value),
    );
    setYAML(doc.toString({ lineWidth: 0 }));
    setDirty(true);
  };
  const set = (path, value) => patch([[path, value]]);
  const remove = (path) => {
    if (!doc || parseError) {
      message.error("请先修正 YAML 语法");
      return;
    }
    doc.deleteIn(Array.isArray(path) ? path : path.split("."));
    setYAML(doc.toString({ lineWidth: 0 }));
    setDirty(true);
  };
  const option = (changes) => {
    setOptions((v) => ({ ...v, ...changes }));
    setDirty(true);
  };
  const groupProps = { val, set, remove, patch, hosts, defaults: boot.defaults || {} };
  const input = (path, placeholder = "", extra = {}) => (
    <Input
      aria-label={extra["aria-label"] || path}
      value={val(path)}
      placeholder={placeholder}
      onChange={(e) => set(path, e.target.value)}
      {...extra}
    />
  );
  const arrayInput = (path, label) => {
    const values = val(path, []);
    if (!Array.isArray(values) || values.some((value) => typeof value !== "string"))
      return <Alert type="error" message={`${label}必须是字符串数组，请在 YAML 中修改`} />;
    return <NetworkArrayInput label={label} value={values} onChange={(items) => set(path, items)} />;
  };
  const body = (operation, scope = mode) => ({ operation, scope, yaml, options });

  async function load() {
    const [data, current, history] = await Promise.all([
      api("bootstrap"),
      api("cluster"),
      api("tasks"),
    ]);
    setBoot(data);
    setYAML(data.yaml);
    setOptions({ ...data.options, offline: true });
    setDirty(false);
    setCluster(current);
    setTasks(history);
    if (history.length) setSelected(history[0].id);
    setLoaded(true);
  }
  async function refreshCluster() {
    setClusterLoading(true);
    try {
      setCluster(await api("cluster"));
    } catch (e) {
      message.error(e.message);
    } finally {
      setClusterLoading(false);
    }
  }
  async function probeInterfaces(manual = false) {
    const host = hosts[0];
    if (!host?.address) {
      if (manual) message.warning("请先填写第一台节点的地址");
      return;
    }
    const reqKey = hostsProbeKey;
    setNicState((cur) => ({ ...cur, loading: true, key: reqKey }));
    try {
      const res = await api("network/interfaces", {
        method: "POST",
        body: JSON.stringify({ hosts: [host] }),
      });
      const items = Array.isArray(res.interfaces) ? res.interfaces : [];
      const errors = Array.isArray(res.errors) ? res.errors : [];
      setNicState({
        loading: false,
        items,
        errors,
        node: res.node,
        key: reqKey,
      });
      if (manual) {
        if (items.length > 0) {
          message.success(
            `已从第一台节点 ${res.node} 读取到 ${items.length} 个网卡`,
          );
        } else if (errors.length > 0) {
          message.warning(`未能读取节点网卡：${errors[0].node} ${errors[0].error}`);
        } else {
          message.info("未发现可用的宿主机网卡");
        }
      }
    } catch (e) {
      setNicState((cur) => ({ ...cur, loading: false, key: reqKey }));
      if (manual) message.error(e.message);
    }
  }
  async function probeDisks() {
    const key = disksProbeKey;
    setDiskState({ loading: true, nodes: [], key });
    try {
      const result = await api("storage/disks", {
        method: "POST",
        body: JSON.stringify({ hosts }),
      });
      setDiskState({ loading: false, nodes: result.nodes, key });
    } catch (e) {
      setDiskState({
        loading: false,
        nodes: hosts.map((host) => ({ node: host.name, disks: [], error: e.message })),
        key,
      });
    }
  }
  function openCreate() {
    const running = tasks.find(
      (t) => t.state === "running" && t.operation !== "add-nodes",
    );
    if (running) {
      setMode("create");
      chooseTask(running);
      return;
    }
    if (mode === "manage") {
      manageDraft.current = { yaml, options, dirty };
      const draft = createDraft.current || {
        yaml: boot.yaml || boot.defaultYaml,
        options: { ...boot.options, initializeRegistry: true },
        dirty: false,
      };
      setYAML(draft.yaml);
      setOptions(draft.options);
      setDirty(draft.dirty);
      setStep(0);
      setConfigView("form");
    }
    createInitialized.current = true;
    setOptions((current) => ({ ...current, offline: true }));
    setMode("create");
    setPage("config");
  }
  function configureCluster() {
    if (mode === "create") {
      if (createInitialized.current)
        createDraft.current = { yaml, options, dirty };
      const draft = manageDraft.current || {
        yaml: cluster.configYaml,
        options: { ...options, initializeRegistry: false },
        dirty: false,
      };
      setYAML(draft.yaml);
      setOptions(draft.options);
      setDirty(draft.dirty);
    }
    setMode("manage");
    setStep(0);
    setConfigView("form");
    setPage("config");
  }
  async function importCluster(file) {
    const previous = { yaml, options, dirty };
    if (await importYAML(file)) {
      const raw = await file.text();
      try {
        await api("config", {
          method: "PUT",
          body: JSON.stringify({
            scope: "manage",
            yaml: raw,
            options: { ...options, initializeRegistry: false },
          }),
        });
        setCluster((current) => ({
          ...current,
          configYaml: raw,
          configSource: "手动导入的 KK 配置",
        }));
        if (mode === "create" && createInitialized.current)
          createDraft.current = previous;
        manageDraft.current = null;
        setOptions({ ...options, initializeRegistry: false });
        setMode("manage");
        setDirty(false);
      } catch (e) {
        setYAML(previous.yaml);
        setDirty(previous.dirty);
        message.error(e.message);
      }
    }
    return false;
  }
  useEffect(() => {
    load().catch((e) => {
      setConnectionError(e.message);
      setLoaded(true);
    });
  }, []);
  useEffect(() => {
    if (page !== "config" || !accessHost) return;
    const changes = [];
    for (const [path, scheme, port, suffix] of accessEndpoints) {
      const current = val(path);
      const previous = `${scheme}://${previousAccessHost.current}:${port}${suffix}`;
      const next = `${scheme}://${accessHost}:${port}${suffix}`;
      if ((!current || current === previous) && current !== next)
        changes.push([path, next]);
    }
    previousAccessHost.current = accessHost;
    if (changes.length) patch(changes);
  }, [page, activeGroup, accessHost]);
  useEffect(() => {
    if (
      page === "config" &&
      configView === "form" &&
      activeGroup === "network" &&
      hostsProbeKey &&
      hostsProbeKey !== nicState.key &&
      !nicState.loading
    ) {
      probeInterfaces(false);
    }
  }, [page, configView, activeGroup, hostsProbeKey, nicState.key, nicState.loading]);
  useEffect(() => {
    if (
      page === "config" && configView === "form" && activeGroup === "storage" &&
      options.storage === "ceph" && disksProbeKey &&
      disksProbeKey !== diskState.key && !diskState.loading
    ) {
      probeDisks();
    }
  }, [page, configView, activeGroup, options.storage, disksProbeKey, diskState.key, diskState.loading]);
  useEffect(() => {
    const warn = (e) => {
      if (dirty) {
        e.preventDefault();
        e.returnValue = "";
      }
    };
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty]);
  useEffect(() => {
    if (!selected || page !== "progress") return;
    let cancelled = false,
      timer,
      offset = 0;
    setLog("");
    setTask(null);
    setSearch("");
    async function poll() {
      try {
        const [current, output] = await Promise.all([
          api("tasks/" + selected),
          api("tasks/" + selected + "/log?offset=" + offset),
        ]);
        if (cancelled) return;
        offset = output.offset;
        setTask(current);
        setConnectionError("");
        if (output.content)
          setLog((v) =>
            (v + output.content.replace(/\x1b\[[0-9;]*[a-zA-Z]/g, "")).slice(
              -1000000,
            ),
          );
        const history = await api("tasks");
        if (!cancelled) setTasks(history);
        if (current.state === "running" || !output.done)
          timer = setTimeout(poll, output.content.length > 60000 ? 50 : 1200);
      } catch (e) {
        if (!cancelled) {
          setConnectionError("日志连接中断：" + e.message);
          timer = setTimeout(poll, 3000);
        }
      }
    }
    poll();
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [selected, page]);
  useEffect(() => {
    if (autoScroll && logRef.current)
      logRef.current.scrollTop = logRef.current.scrollHeight;
  }, [log, autoScroll]);

  async function save() {
    setSaving(true);
    try {
      await api("config", {
        method: "PUT",
        body: JSON.stringify(body("install")),
      });
      setDirty(false);
      if (mode === "manage")
        setCluster((current) => ({
          ...current,
          configYaml: yaml,
          configSource: "Web 保存的 KK 配置",
        }));
      message.success("配置已保存在安装机");
      return true;
    } catch (e) {
      message.error(e.message);
      return false;
    } finally {
      setSaving(false);
    }
  }
  async function prepare(
    operation = mode === "manage" ? "add-nodes" : "install",
  ) {
    if (parseError) {
      message.error(parseError);
      return;
    }
    if (!hosts.length) {
      message.error("请先添加节点或导入已有配置");
      setStep(configGroups.findIndex((group) => group.key === "hosts"));
      return;
    }
    if (
      operation === "install" &&
      val("spec.controlPlaneEndpoint.internalLoadbalancer") === "kube-vip" &&
      !String(val("spec.controlPlaneEndpoint.address")).trim()
    ) {
      message.error("请填写控制面 VIP");
      setStep(configGroups.findIndex((group) => group.key === "controlPlaneEndpoint"));
      return;
    }
    try {
      const request = body(operation);
      const plan = await api("plan", {
        method: "POST",
        body: JSON.stringify(request),
      });
      setReview({ ...plan, request });
    } catch (e) {
      message.error(e.message);
    }
  }
  function chooseTask(t) {
    setSelected(t.id);
    setPage("progress");
    setTasks((prev) => [t, ...prev.filter((x) => x.id !== t.id)]);
  }
  async function start() {
    setStarting(true);
    try {
      await api("config", {
        method: "PUT",
        body: JSON.stringify(review.request),
      });
      setDirty(false);
      const result = await api("tasks", {
        method: "POST",
        body: JSON.stringify(review.request),
      });
      setReview(null);
      chooseTask(result);
    } catch (e) {
      message.error(e.message);
    } finally {
      setStarting(false);
    }
  }
  const nodeRoles = (name) =>
    roles
      .filter(
        (r) =>
          roleNodeNames(roleGroups[r.value] || []).includes(name) ||
          (r.value === "control-plane" &&
            roleNodeNames(roleGroups.master || []).includes(name)),
      )
      .map((r) => r.value);
  function openNodeEditor(host = null, copy = false) {
    const node = host ? {
      ...host,
      roles: nodeRoles(host.name),
      auth: host.privateKeyPath
        ? "key"
        : host.privateKey
          ? "inline"
          : "password",
    } : null;
    setEditNode(copy ? null : node);
    setCopyNode(copy ? node : null);
    setNodeOpen(true);
  }
  function saveNode(values) {
    const { roles: chosen } = values;
    const previous = hosts.find((h) => h.name === editNode?.name) || {};
    const host = nodeConfig({ ...previous, ...values });
    const nextHosts = editNode
      ? hosts.map((h) => (h.name === editNode.name ? host : h))
      : [...hosts, host];
    const groups = Object.fromEntries(
      Object.entries(roleGroups).map(([r, entries]) => [
        r,
        roles.some((role) => role.value === r) || r === "master"
          ? roleNodeNames(entries).filter((n) => n !== editNode?.name && n !== host.name)
          : roleNodeNames(entries).map((n) => (n === editNode?.name ? host.name : n)),
      ]),
    );
    chosen.forEach((r) => {
      groups[r] = [...(groups[r] || []), host.name];
    });
    let cephNodes = val("spec.storage.ceph.nodes", []);
    if (editNode && host.name !== editNode.name)
      cephNodes = cephNodes.map((n) =>
        n.name === editNode.name ? { ...n, name: host.name } : n,
      );
    const changes = [
      ["spec.hosts", nextHosts],
      ["spec.roleGroups", groups],
      ["spec.storage.ceph.nodes", cephNodes],
    ];
    patch(changes);
    setNodeOpen(false);
  }
  function addBatchNodes({ nodes, roleGroups: batchGroups }) {
    const groups = Object.fromEntries(
      Object.entries(roleGroups).map(([role, names]) => [role, [...names]]),
    );
    for (const [role, entries] of Object.entries(batchGroups))
      groups[role] = [...(groups[role] || []), ...entries];
    patch([
      ["spec.hosts", [...hosts, ...nodes.map(nodeConfig)]],
      ["spec.roleGroups", groups],
    ]);
    setBatchNodeOpen(false);
  }
  function removeNode(host) {
    modal.confirm({
      title: "从配置中移除 " + host.name + "？",
      content: "仅修改待安装配置，不会连接或删除机器。",
      okText: "移除",
      cancelText: "取消",
      onOk: () =>
        patch([
          ["spec.hosts", hosts.filter((h) => h.name !== host.name)],
          [
            "spec.roleGroups",
            Object.fromEntries(
              Object.entries(roleGroups).map(([r, entries]) => [
                r,
                roleNodeNames(entries).filter((n) => n !== host.name),
              ]),
            ),
          ],
          [
            "spec.storage.ceph.nodes",
            val("spec.storage.ceph.nodes", []).filter(
              (n) => n.name !== host.name,
            ),
          ],
        ]),
    });
  }
  async function importYAML(file) {
    if (file.size > 1024 * 1024) {
      message.error("配置文件不能大于 1 MiB");
      return false;
    }
    const raw = await file.text();
    try {
      const parsed = parseDocument(raw);
      if (parsed.errors.length) throw parsed.errors[0];
      if (parsed.get("kind") !== "Cluster")
        throw new Error("请选择 KK 原生 Cluster 配置");
      setYAML(raw);
      setDirty(true);
      message.success("配置已导入，保存后生效");
      return true;
    } catch (e) {
      message.error(e.message);
    }
    return false;
  }
  const retry = () =>
    modal.confirm({
      title: "继续此安装任务？",
      content: "使用任务保存的配置和选项，跳过已完成的步骤，从失败或中断的步骤继续。",
      okText: "继续执行",
      cancelText: "取消",
      onOk: async () => {
        try {
          chooseTask(
            await api("tasks/" + task.id + "/retry", { method: "POST" }),
          );
        } catch (e) {
          message.error(e.message);
        }
      },
    });
  const stop = () =>
    modal.confirm({
      title: "停止当前任务？",
      content:
        "当前 Task 完成后停止后续步骤；已完成的节点初始化和组件安装保留。",
      okText: "停止任务",
      okButtonProps: { danger: true },
      cancelText: "继续执行",
      onOk: async () => {
        try {
          await api("tasks/" + task.id + "/stop", { method: "POST" });
          message.info("已请求停止，等待当前 Task 返回");
        } catch (e) {
          message.error(e.message);
        }
      },
    });

  if (!loaded)
    return (
      <div className="loading">
        <Space direction="vertical" size={16} align="center">
          <Spin size="large" />
          <Text type="secondary">正在读取集群信息…</Text>
        </Space>
      </div>
    );

  const networkPage = (
    <>
      <Section
        title="集群网络（network）"
        extra={
          <Space size="small">
            <Button
              size="small"
              icon={<ReloadOutlined />}
              loading={nicState.loading}
              disabled={!hostsProbeKey}
              onClick={() => probeInterfaces(true)}
            >
              读取网卡
            </Button>
            <Tag color="blue">KCN</Tag>
          </Space>
        }
      >
        {(() => {
          const currentNic = val("spec.network.kcn.managementInterface");
          const selectedIface = nicState.items.find((i) => i.name === currentNic);
          const nicHelp = nicState.loading
            ? "正在通过 SSH 读取第一台节点网卡…"
            : nicState.node && !nicState.errors.length
              ? `已从第一台节点 ${nicState.node} 读取到 ${nicState.items.length} 个网卡`
              : nicState.errors.length > 0
                ? `自动读取失败（${nicState.errors[0].node}: ${nicState.errors[0].error}），可手动输入或点击右上角重试`
                : hostsProbeKey
                  ? "可从下拉选择或直接输入网卡名"
                  : "填写第一台节点后自动读取网卡，也可直接手动输入";
          const mtuHelp =
            selectedIface && selectedIface.mtu > 0
              ? `网卡 MTU ${selectedIface.mtu}，默认填入 ${Math.max(576, selectedIface.mtu - 100)}（预留 100 字节封装开销），可手动调整`
              : "选择网卡后自动填入，可手动调整";
          return (
            <div className="two-cols">
              <Field label="管理网卡" configKey="managementInterface" help={nicHelp}>
                <AutoComplete
                  aria-label="spec.network.kcn.managementInterface"
                  className="full-width"
                  allowClear
                  value={currentNic}
                  placeholder={
                    nicState.loading
                      ? "正在读取节点网卡…"
                      : "选择或输入网卡名（如 ens3、eth0）"
                  }
                  onChange={(v) => {
                    const changes = [["spec.network.kcn.managementInterface", v || ""]];
                    const iface = nicState.items.find((item) => item.name === v);
                    if (iface) {
                      const mtu = val("spec.network.kcn.mtu", null);
                      if (iface.mtu > 0) {
                        const suggestedMTU = Math.max(576, iface.mtu - 100);
                        if (!mtu || mtu === autoMTU.current)
                          changes.push(["spec.network.kcn.mtu", suggestedMTU]);
                        autoMTU.current = suggestedMTU;
                      }
                      const encapNetworks = [...new Set([
                        ...val("spec.network.kcn.encapNetworks", []),
                        ...(iface.cidrs || []),
                      ])];
                      changes.push(["spec.network.kcn.encapNetworks", encapNetworks]);
                      changes.push(["spec.network.kcn.intranetNetworks", [...new Set([
                        ...val("spec.network.kcn.intranetNetworks", []),
                        ...encapNetworks,
                        val("spec.network.kubePodsCIDR"),
                        val("spec.network.kubeServiceCIDR"),
                      ].filter(Boolean))]]);
                    }
                    patch(changes);
                  }}
                  filterOption={(inputValue, option) =>
                    String(option?.value || "")
                      .toLowerCase()
                      .includes(String(inputValue || "").toLowerCase())
                  }
                  options={nicState.items.map((iface) => ({
                    value: iface.name,
                    label: (
                      <div
                        style={{
                          display: "flex",
                          justifyContent: "space-between",
                          alignItems: "center",
                          gap: 8,
                        }}
                      >
                        <Space size={4}>
                          <strong>{iface.name}</strong>
                          {iface.matchesNodeIP && (
                            <Tag color="blue" style={{ marginInlineEnd: 0 }}>
                              推荐
                            </Tag>
                          )}
                          {iface.state === "UP" && (
                            <Tag color="green" style={{ marginInlineEnd: 0 }}>
                              UP
                            </Tag>
                          )}
                        </Space>
                        <Text type="secondary" style={{ fontSize: 12 }}>
                          {[
                            iface.cidrs?.length ? iface.cidrs[0] : "",
                            iface.mtu ? `MTU ${iface.mtu}` : "",
                          ]
                            .filter(Boolean)
                            .join(" · ")}
                        </Text>
                      </div>
                    ),
                  }))}
                />
              </Field>
              <Field label="MTU" configKey="mtu" help={mtuHelp}>
                <InputNumber
                  aria-label="KCN MTU"
                  className="full-width"
                  value={val("spec.network.kcn.mtu", null)}
                  onChange={(v) =>
                    v === null
                      ? remove(["spec", "network", "kcn", "mtu"])
                      : set("spec.network.kcn.mtu", v)
                  }
                />
              </Field>
            </div>
          );
        })()}
        <div className="two-cols">
          <Field label="Pod CIDR" configKey="kubePodsCIDR">{input("spec.network.kubePodsCIDR")}</Field>
          <Field label="Service CIDR" configKey="kubeServiceCIDR">
            {input("spec.network.kubeServiceCIDR")}
          </Field>
        </div>
        <div className="two-cols">
          <Field label="封装网段" configKey="encapNetworks">
            {arrayInput("spec.network.kcn.encapNetworks", "封装网段")}
          </Field>
          <Field label="内网网段" configKey="intranetNetworks" help="包含节点网段、Pod 和 Service 网段">
            {arrayInput("spec.network.kcn.intranetNetworks", "内网网段")}
          </Field>
        </div>
        <div className="switch-row">
          <span>
            <b>KCN Gateway</b>
          </span>
          <Switch
            checked={val("spec.network.kcn.gateway.enabled", true)}
            onChange={(v) => set("spec.network.kcn.gateway.enabled", v)}
          />
        </div>
      </Section>
      <NetworkConfiguration {...groupProps} />
    </>
  );
  const storagePage = (
    <>
      <Section
        title="存储配置（storage）"
        description="普通业务卷使用默认 StorageClass；ModelDev 共享空间沿用 ani-cephfs。"
      >
        <Field label="存储方案" configKey="storage">
          <Segmented
            value={options.storage}
            onChange={(v) => option({ storage: v })}
            options={[
              { value: "ceph", label: "Ceph" },
              { value: "local", label: "Local Path" },
            ]}
          />
        </Field>
        {options.storage === "ceph" ? (
          <>
            <div className="two-cols">
              <Field label="副本数" configKey="replicaSize" help="留空由 Ceph 按存储节点数确定">
                <InputNumber
                  aria-label="Ceph 副本数"
                  min={1}
                  className="full-width"
                  value={val("spec.storage.ceph.replicaSize", null)}
                  onChange={(v) =>
                    v === null
                      ? remove(["spec", "storage", "ceph", "replicaSize"])
                      : set("spec.storage.ceph.replicaSize", v)
                  }
                />
              </Field>
            </div>
            <div className="disk-table-caption">
              <div className="table-caption">
                Ceph 数据盘（devices）{" "}
                <span>按节点选择空数据盘，也可输入设备路径后回车添加。</span>
              </div>
              <Button
                icon={<ReloadOutlined />}
                loading={diskState.loading}
                disabled={!disksProbeKey}
                onClick={probeDisks}
              >
                读取磁盘
              </Button>
            </div>
            <Table
              size="small"
              pagination={false}
              rowKey="name"
              dataSource={hosts}
              locale={{ emptyText: "请先添加节点" }}
              columns={[
                {
                  title: "节点（name）", dataIndex: "name", width: 220,
                  render: (name, host) => (
                    <Space direction="vertical" size={0}>
                      <span>{name}</span>
                      <Text type="secondary">{host.address}</Text>
                    </Space>
                  ),
                },
                {
                  title: "数据盘（devices）",
                  render: (_, host) => {
                    const node = diskState.nodes.find((item) => item.node === host.name);
                    return (
                      <>
                        <Select
                          aria-label={host.name + " 数据盘"}
                          className="full-width"
                          mode="tags"
                          placeholder="选择或输入设备路径"
                          loading={diskState.loading}
                          optionLabelProp="value"
                          optionFilterProp="label"
                          options={(node?.disks || []).map((disk) => ({
                            value: disk.name,
                            label: [disk.name, diskSize(disk.size), disk.model, disk.unavailable].filter(Boolean).join(" · "),
                            disabled: !!disk.unavailable,
                          }))}
                          notFoundContent={diskState.loading ? "正在读取磁盘…" : "未发现磁盘，可手动输入路径"}
                          value={
                            val("spec.storage.ceph.nodes", []).find(
                              (n) => n.name === host.name,
                            )?.devices || []
                          }
                          onChange={(devices) => {
                            const nodes = val("spec.storage.ceph.nodes", []).filter(
                              (n) => n.name !== host.name,
                            );
                            if (devices.length)
                              nodes.push({
                                ...val("spec.storage.ceph.nodes", []).find(
                                  (n) => n.name === host.name,
                                ),
                                name: host.name,
                                devices,
                              });
                            set("spec.storage.ceph.nodes", nodes);
                          }}
                        />
                        {node?.error && <Text type="danger">{node.error}</Text>}
                      </>
                    );
                  },
                },
              ]}
            />
          </>
        ) : (
          <Alert
            type="info"
            showIcon
            message="Local Path 提供节点本地存储；ModelDev 的 ani-cephfs 和可选的 ani-block 需按实际环境提供。"
          />
        )}
      </Section>
      <StorageConfiguration {...groupProps} ceph={options.storage === "ceph"} />
    </>
  );
  const registryPage = (
    <>
      <Section title="私有仓库（registry）" extra={<Tag>{val("spec.registry.type") === "harbor" ? "Harbor" : "Registry"}</Tag>}>
        {mode === "create" && (
          <div className="switch-row first">
            <span>
              <b>初始化 Registry（initializeRegistry）</b>
              <small>已准备好外部仓库时关闭</small>
            </span>
            <Switch
              checked={options.initializeRegistry}
              onChange={(v) => option({ initializeRegistry: v })}
            />
          </div>
        )}
        <div className="two-cols">
          <Field label="仓库地址" configKey="privateRegistry" help="仅填写域名或 IP:端口">
            <RegistryAddressInput
              value={val("spec.registry.privateRegistry")}
              onChange={(address, previous) => {
                if (address === val("spec.registry.privateRegistry")) return;
                const oldPath = ["spec", "registry", "auths", previous];
                const newPath = ["spec", "registry", "auths", address];
                const auth = previous && doc.getIn(oldPath, true);
                const changes = [["spec.registry.privateRegistry", address]];
                if (auth && address && previous !== address && !doc.hasIn(newPath)) {
                  doc.deleteIn(oldPath);
                  changes.push([newPath, auth]);
                }
                patch(changes);
              }}
            />
          </Field>
          <Field label="仓库数据目录" configKey="registryDataDir" help="留空沿用 KK 默认值">
            {input("spec.registry.registryDataDir")}
          </Field>
        </div>
        <div className="two-cols">
          <Field label="仓库类型" configKey="type">
            <Select
              aria-label="仓库类型"
              className="full-width"
              value={val("spec.registry.type", "")}
              options={[
                { value: "", label: "Registry（推荐）" },
                { value: "harbor", label: "Harbor" },
              ]}
              onChange={(v) => set("spec.registry.type", v)}
            />
          </Field>
        </div>
        {val("spec.registry.type") === "harbor" && (
          <Alert
            type="warning"
            showIcon
            className="space-bottom"
            message="内置初始化 Harbor 会安装 Docker/containerd 并要求预建 Project 与凭据，与 K8s 节点复用时可能影响 containerd 配置；常规离线安装建议使用默认 Registry。"
          />
        )}
      </Section>
      <RegistryConfiguration {...groupProps} />
    </>
  );
  const servicePage = (
    <>
      <Section title="访问入口（Access Endpoints）" description="默认使用 VIP 或第一台节点 IP，可按实际入口修改。">
        <div className="two-cols">
          <Field label="Console" configKey="consoleURL">{input("spec.ani.public.consoleURL")}</Field>
          <Field label="Boss Console" configKey="bossURL">{input("spec.ani.public.bossURL")}</Field>
          <Field label="Session WebSocket" configKey="sessionWebSocketURL">
            {input("spec.ani.public.sessionWebSocketURL")}
          </Field>
          <Field label="业务 Harbor" configKey="harborURL">
            {input("spec.ani.public.harborURL")}
          </Field>
          <Field label="推理 Gateway" configKey="inference.gateway.publicBaseURL">
            {input("spec.ani.inference.gateway.publicBaseURL")}
          </Field>
        </div>
      </Section>
      <ANIConfiguration {...groupProps} />
    </>
  );

  const confirmPage = (
    <>
      <Section title="安装材料（Installation Materials）">
        {mode === "manage" && (
          <Field label="安装方式" configKey="offline">
            <Segmented
              value={options.offline ? "offline" : "online"}
              options={[
                { label: "离线安装", value: "offline" },
                { label: "在线安装", value: "online" },
              ]}
              onChange={(v) => option({ offline: v === "offline" })}
            />
          </Field>
        )}
        {options.offline && (
          <Field label="离线包路径" configKey="artifact" help="手动选择 Web 运行机器上的离线包。">
            <Space.Compact block>
              <Input aria-label="离线包路径" readOnly value={options.artifact || ""} placeholder="请选择离线包" />
              <Button icon={<FolderOpenOutlined />} onClick={() => setArtifactPickerOpen(true)}>
                选择离线包
              </Button>
            </Space.Compact>
          </Field>
        )}
        <div className="static-path">
          <span>执行目录（workDir）</span>
          <code>{boot.workDir}</code>
        </div>
        {mode === "create" && (
          <Space wrap className="space-top">
            <Button
              icon={<CloudServerOutlined />}
              onClick={() => prepare("registry")}
            >
              仅初始化 Registry
            </Button>
            {options.offline && (
              <Button icon={<UploadOutlined />} onClick={() => prepare("images")}>
                仅导入镜像
              </Button>
            )}
          </Space>
        )}
      </Section>
    </>
  );

  return (
    <div className="shell">
      <aside className="sidebar">
        <div className="brand">
          <div className="brand-mark">a</div>
          <div>
            <strong>ANI</strong>
            <span>集群安装</span>
          </div>
        </div>
        <div className="nav-label">部署工作区</div>
        <button
          className={
            "nav-item " +
            (["clusters", "manage"].includes(page) ||
            (["config", "progress"].includes(page) && mode === "manage")
              ? "active"
              : "")
          }
          onClick={() => {
            setPage("clusters");
            refreshCluster();
          }}
        >
          <ApartmentOutlined />
          集群概览
        </button>
        <button
          className={
            "nav-item " +
            (["config", "progress"].includes(page) && mode === "create"
              ? "active"
              : "")
          }
          onClick={openCreate}
        >
          <SettingOutlined />
          新建集群
        </button>
        <div className="sidebar-footer">
          <span className="local-dot" />
          本地安装器<small>KubeKey 3.1</small>
        </div>
      </aside>
      <div className="workspace">
        <main>
          {connectionError && (
            <Alert
              type="error"
              message={connectionError}
              action={
                <Button
                  size="small"
                  onClick={() => load().catch((e) => message.error(e.message))}
                >
                  重连
                </Button>
              }
              className="space-bottom"
            />
          )}
          <div className="page-heading">
            <div>
              <Title level={2}>
                {["config", "progress"].includes(page) && mode === "create"
                  ? "安装 ANI 集群（Install ANI Cluster）"
                  : pageNames[page]}
              </Title>
            </div>
            {page === "config" ? (
              <Space wrap>
                {tasks.some((t) =>
                  mode === "manage"
                    ? t.operation === "add-nodes"
                    : t.operation !== "add-nodes",
                ) && (
                  <Button
                    onClick={() =>
                      chooseTask(
                        tasks.find((t) =>
                          mode === "manage"
                            ? t.operation === "add-nodes"
                            : t.operation !== "add-nodes",
                        ),
                      )
                    }
                  >
                    查看安装进度
                  </Button>
                )}
                <Upload
                  beforeUpload={async (file) => {
                    await importYAML(file);
                    return false;
                  }}
                  showUploadList={false}
                  accept=".yaml,.yml"
                >
                  <Button icon={<UploadOutlined />}>导入 YAML</Button>
                </Upload>
                <Button icon={<SaveOutlined />} onClick={save} loading={saving}>
                  {dirty ? "保存配置" : "配置已保存"}
                </Button>
              </Space>
            ) : ["clusters", "manage"].includes(page) ? (
              <Space>
                <Button
                  icon={<ReloadOutlined />}
                  loading={clusterLoading}
                  onClick={refreshCluster}
                >
                  重新检测
                </Button>
                {page === "clusters" ? (
                  <Button
                    type="primary"
                    icon={<PlusOutlined />}
                    onClick={openCreate}
                  >
                    新建集群
                  </Button>
                ) : (
                  <Button onClick={() => setPage("clusters")}>返回概览</Button>
                )}
              </Space>
            ) : (
              <Space wrap>
                {tasks.length > 1 && (
                  <Select
                    aria-label="切换历史任务"
                    style={{ minWidth: 260 }}
                    value={selected || undefined}
                    onChange={(id) => {
                      const target = tasks.find((t) => t.id === id);
                      if (target) chooseTask(target);
                    }}
                    options={tasks.map((t) => ({
                      value: t.id,
                      label: `${operationNames[t.operation] || t.operation} · ${time(t.createdAt)}`,
                    }))}
                  />
                )}
                <Button
                  icon={<ArrowLeftOutlined />}
                  onClick={() => {
                    setPage("config");
                  }}
                >
                  返回配置
                </Button>
              </Space>
            )}
          </div>
          {page === "clusters" ? (
            <ClusterHome
              cluster={cluster}
              onCreate={openCreate}
              onManage={() => setPage("manage")}
            />
          ) : page === "manage" ? (
            <ClusterManagement
              cluster={cluster}
              onConfigure={configureCluster}
              onImport={importCluster}
              onProgress={
                tasks.some((t) => t.operation === "add-nodes")
                  ? () => {
                      setMode("manage");
                      chooseTask(
                        tasks.find((t) => t.operation === "add-nodes"),
                      );
                    }
                  : null
              }
            />
          ) : page === "config" ? (
            <>
              <Card className="steps-card">
                {mode === "create" && (
                  <div
                    className="steps-scroll"
                    tabIndex={0}
                    aria-label="安装阶段"
                  >
                    <Steps
                      className="main-stage-steps"
                      responsive={false}
                      size="small"
                      current={0}
                      labelPlacement="vertical"
                      items={(boot.stages || []).map((stage) => ({
                        title: stage.title,
                      }))}
                    />
                  </div>
                )}
                <div className="configuration-toolbar">
                  <Tabs
                    activeKey={String(step)}
                    onChange={(key) => setStep(Number(key))}
                    items={configGroups.map((group, index) => ({
                      key: String(index),
                      label: (
                        <Space direction="vertical" size={0} align="center">
                          <span>{group.label}</span>
                          <Text type="secondary" className="config-group-key">{group.english}</Text>
                        </Space>
                      ),
                    }))}
                  />
                  <Segmented
                    aria-label="配置编辑方式"
                    value={configView}
                    onChange={setConfigView}
                    options={[
                      { value: "form", label: "表单" },
                      { value: "yaml", label: "YAML" },
                    ]}
                  />
                </div>
              </Card>
              {configView === "yaml" ? (
                <Card
                  className="section"
                  title="Cluster YAML"
                  extra={
                    <Button
                      icon={<DownloadOutlined />}
                      onClick={() =>
                        download(
                          (val("metadata.name") || "cluster") + ".yaml",
                          yaml,
                        )
                      }
                    >
                      导出 YAML
                    </Button>
                  }
                >
                  <NativeConfigEditor
                    value={yaml}
                    error={parseError}
                    onChange={(value) => {
                      setYAML(value);
                      setDirty(true);
                    }}
                  />
                </Card>
              ) : parseError || formError ? (
                <Alert
                  type="error"
                  message="配置 YAML 有误"
                  description={parseError || formError}
                  action={
                    <Button onClick={() => setConfigView("yaml")}>
                      编辑 YAML
                    </Button>
                  }
                />
              ) : (
                <div className="config-grid">
                  <Form layout="vertical" component="div" requiredMark={false}>
                    {activeGroup === "hosts" && (
                      <>
                        <Section
                          title="集群节点（hosts / roleGroups）"
                          extra={
                            <Space>
                              <Button onClick={() => setBatchNodeOpen(true)}>
                                批量添加
                              </Button>
                              <Button
                                type="primary"
                                icon={<PlusOutlined />}
                                onClick={() => openNodeEditor()}
                              >
                                添加节点
                              </Button>
                            </Space>
                          }
                        >
                          <Table
                            className="node-table"
                            size="middle"
                            tableLayout="fixed"
                            pagination={false}
                            rowKey="name"
                            dataSource={hosts}
                            scroll={{ x: 900 }}
                            locale={{
                              emptyText: (
                                <Empty
                                  image={Empty.PRESENTED_IMAGE_SIMPLE}
                                  description="添加待安装节点，或导入已有 Cluster YAML"
                                />
                              ),
                            }}
                            columns={[
                              {
                                title: (
                                  <Space direction="vertical" size={0}>
                                    <span>节点</span>
                                    <Text type="secondary">name</Text>
                                  </Space>
                                ),
                                dataIndex: "name",
                                width: "24%",
                                render: (name, h) => (
                                  <div className="node-name">
                                    <CloudServerOutlined />
                                    <span>
                                      <b title={name}>{name}</b>
                                      <small>
                                        {h.user || "root"} ·{" "}
                                        {h.gpu ? h.gpu.toUpperCase() : "CPU"}
                                      </small>
                                    </span>
                                  </div>
                                ),
                              },
                              {
                                title: (
                                  <Space direction="vertical" size={0}>
                                    <span>地址</span>
                                    <Text type="secondary">address</Text>
                                  </Space>
                                ),
                                dataIndex: "address",
                                width: "30%",
                                render: (address, h) => (
                                  <span className="address-cell" title={address}>
                                    {address}
                                    <small>
                                      {h.internalAddress &&
                                      h.internalAddress !== address
                                        ? "内网 " + h.internalAddress
                                        : "SSH / 集群内网"}
                                    </small>
                                  </span>
                                ),
                              },
                              {
                                title: (
                                  <Space direction="vertical" size={0}>
                                    <span>角色</span>
                                    <Text type="secondary">roleGroups</Text>
                                  </Space>
                                ),
                                render: (_, h) => (
                                  <div className="role-tags">
                                    {nodeRoles(h.name).map((r) => (
                                      <Tag
                                        key={r}
                                        color={
                                          r === "control-plane"
                                            ? "blue"
                                            : undefined
                                        }
                                      >
                                        {
                                          roles.find((x) => x.value === r)
                                            ?.label
                                        }
                                      </Tag>
                                    ))}
                                  </div>
                                ),
                              },
                              {
                                title: (
                                  <Space direction="vertical" size={0} align="center">
                                    <span>操作</span>
                                    <Text type="secondary">Actions</Text>
                                  </Space>
                                ),
                                width: 144,
                                align: "center",
                                fixed: "right",
                                render: (_, h) => (
                                  <Space size={4}>
                                    <Tooltip title="编辑节点">
                                      <Button
                                        type="text"
                                        aria-label={"编辑 " + h.name}
                                        icon={<EditOutlined />}
                                        onClick={() => openNodeEditor(h)}
                                      />
                                    </Tooltip>
                                    <Tooltip title="复制节点">
                                      <Button
                                        type="text"
                                        aria-label={"复制 " + h.name}
                                        icon={<CopyOutlined />}
                                        onClick={() => openNodeEditor(h, true)}
                                      />
                                    </Tooltip>
                                    <Tooltip title="移除节点">
                                      <Button
                                        type="text"
                                        aria-label={"移除 " + h.name}
                                        icon={<DeleteOutlined />}
                                        onClick={() => removeNode(h)}
                                      />
                                    </Tooltip>
                                  </Space>
                                ),
                              },
                            ]}
                          />
                          <div className="table-footer">
                            <Text type="secondary">
                              共 {hosts.length} 个节点
                            </Text>
                          </div>
                        </Section>
                      </>
                    )}
                    {activeGroup === "metadata" && <ClusterInformation {...groupProps} />}
                    {activeGroup === "controlPlaneEndpoint" && <ControlPlaneConfiguration {...groupProps} />}
                    {activeGroup === "kubernetes" && <KubernetesConfiguration {...groupProps} />}
                    {activeGroup === "system" && <SystemConfiguration {...groupProps} />}
                    {activeGroup === "etcd" && <EtcdConfiguration {...groupProps} />}
                    {activeGroup === "network" && networkPage}
                    {activeGroup === "storage" && storagePage}
                    {activeGroup === "dns" && <DNSConfiguration {...groupProps} />}
                    {activeGroup === "registry" && registryPage}
                    {activeGroup === "ani" && servicePage}
                    {activeGroup === "installation" && confirmPage}
                    <div className="wizard-footer">
                      <Button
                        disabled={step === 0}
                        icon={<ArrowLeftOutlined />}
                        onClick={() => setStep((s) => s - 1)}
                      >
                        上一步
                      </Button>
                      <Space>
                        <Button
                          type="text"
                          icon={<CodeOutlined />}
                          onClick={() => setYAMLOpen(true)}
                        >
                          YAML 配置
                        </Button>
                        {step < configGroups.length - 1 ? (
                          <Button
                            type="primary"
                            onClick={() => setStep((s) => s + 1)}
                          >
                            下一步 <ArrowRightOutlined />
                          </Button>
                        ) : (
                          <Button
                            type="primary"
                            icon={<CodeOutlined />}
                            onClick={() =>
                              prepare(
                                mode === "manage" ? "add-nodes" : "install",
                              )
                            }
                          >
                            {mode === "manage" ? "确认扩容配置" : "确认配置"}
                          </Button>
                        )}
                      </Space>
                    </div>
                  </Form>
                </div>
              )}
            </>
          ) : (
            <div className="installation-flow">
              <div className="task-main">
                {!selected ? (
                  <Card className="empty-task">
                    <Empty description="安装执行后，进度和日志会显示在这里">
                      <Button type="primary" onClick={() => setPage("config")}>
                        配置集群
                      </Button>
                    </Empty>
                  </Card>
                ) : !task ? (
                  <div className="loading">
                    <Spin />
                  </div>
                ) : (
                  <>
                    <Card className="task-detail">
                      <div className="task-title">
                        <div>
                          <Space>
                            <Title level={4}>
                              {operationNames[task.operation]}
                            </Title>
                            <Status value={task.state} />
                          </Space>
                          <p>{time(task.createdAt)}</p>
                        </div>
                        <Space>
                          {task.state === "running" && (
                            <Button
                              danger
                              icon={<StopOutlined />}
                              onClick={stop}
                              disabled={task.stopRequested}
                            >
                              {task.stopRequested ? "等待停止" : "停止"}
                            </Button>
                          )}
                          {["failed", "stopped", "interrupted"].includes(
                            task.state,
                          ) && (
                            <Button icon={<ReloadOutlined />} onClick={retry}>
                              继续执行
                            </Button>
                          )}
                          <Button
                            icon={<DownloadOutlined />}
                            href={"/api/tasks/" + task.id + "/download"}
                          >
                            下载日志
                          </Button>
                        </Space>
                      </div>
                      <InstallationProgress
                        task={task}
                        onViewLog={() =>
                          logRef.current?.scrollIntoView({
                            behavior: "smooth",
                            block: "center",
                          })
                        }
                      />
                      {task.error && (
                        <Alert
                          type={task.state === "failed" ? "error" : "warning"}
                          message={task.error}
                          className="space-top"
                        />
                      )}
                    </Card>
                    <Card
                      className="log-card"
                      title={
                        <Space>
                          <CodeOutlined />
                          安装日志
                          {task.state === "running" && (
                            <Tag color="processing">实时</Tag>
                          )}
                        </Space>
                      }
                      extra={
                        <Space>
                          <Input
                            prefix={<FileTextOutlined />}
                            placeholder="筛选日志"
                            aria-label="筛选日志"
                            size="small"
                            value={search}
                            allowClear
                            onChange={(e) => setSearch(e.target.value)}
                            className="log-search"
                          />
                          <span className="autoscroll">
                            <Switch
                              size="small"
                              checked={autoScroll}
                              onChange={setAutoScroll}
                            />
                            自动滚动
                          </span>
                        </Space>
                      }
                    >
                      <div className="terminal" ref={logRef}>
                        <pre>
                          {log
                            ? search
                              ? log
                                  .split("\n")
                                  .filter((line) =>
                                    line
                                      .toLowerCase()
                                      .includes(search.toLowerCase()),
                                  )
                                  .join("\n") || "没有匹配的日志"
                              : log
                            : task.state === "running"
                              ? "等待 KK 输出…"
                              : "该任务暂无日志"}
                        </pre>
                      </div>
                      <div className="log-footer">
                        <span>安装日志</span>
                        <span>
                          {task.state === "running" ? "自动更新" : "执行已结束"}
                        </span>
                      </div>
                    </Card>
                  </>
                )}
              </div>
            </div>
          )}
        </main>
      </div>
      <NodeEditor
        open={nodeOpen}
        node={editNode}
        copyFrom={copyNode}
        names={hosts.map((h) => h.name)}
        onCancel={() => setNodeOpen(false)}
        onSave={saveNode}
      />
      <BatchNodeEditor
        open={batchNodeOpen}
        hosts={hosts}
        namePrefix={val("metadata.name") || "ani"}
        parseAddresses={(addresses) => api("nodes/parse", {
          method: "POST", body: JSON.stringify({ addresses }),
        })}
        onCancel={() => setBatchNodeOpen(false)}
        onSave={addBatchNodes}
      />
      <ArtifactPicker
        open={artifactPickerOpen}
        initialDirectory={boot.workDir}
        browse={(directory) => api("artifact/files?directory=" + encodeURIComponent(directory || ""))}
        onCancel={() => setArtifactPickerOpen(false)}
        onSelect={(artifact) => {
          option({ artifact });
          setArtifactPickerOpen(false);
        }}
      />
      <Modal
        title="Cluster YAML"
        width={960}
        open={yamlOpen}
        onCancel={() => setYAMLOpen(false)}
        footer={
          <Space>
            <Button
              icon={<DownloadOutlined />}
              onClick={() =>
                download((val("metadata.name") || "cluster") + ".yaml", yaml)
              }
            >
              导出 YAML
            </Button>
            <Button onClick={() => setYAMLOpen(false)}>关闭</Button>
            <Button
              type="primary"
              loading={saving}
              onClick={async () => {
                if (await save()) setYAMLOpen(false);
              }}
            >
              保存配置
            </Button>
          </Space>
        }
      >
        <NativeConfigEditor
          value={yaml}
          error={parseError}
          onChange={(value) => {
            setYAML(value);
            setDirty(true);
          }}
        />
      </Modal>
      <Modal
        title={`${operationNames[review?.request.operation] || "安装"}配置确认（Cluster YAML）`}
        open={!!review}
        width={960}
        onCancel={() => setReview(null)}
        okText={review?.request.operation === "install" ? "确认并开始安装" : "确认执行"}
        cancelText="返回配置"
        confirmLoading={starting}
        onOk={start}
      >
        <Input.TextArea
          aria-label="待执行 Cluster YAML"
          className="yaml-editor"
          spellCheck={false}
          readOnly
          rows={22}
          value={review?.request.yaml || ""}
        />
      </Modal>
    </div>
  );
}

createRoot(document.getElementById("root")).render(
  <ConfigProvider
    locale={zhCN}
    theme={{
      token: {
        colorPrimary: "#2963df",
        borderRadius: 6,
        colorBgLayout: "#f5f6f8",
        colorText: "#202939",
        colorTextSecondary: "#727d8e",
        fontFamily:
          '-apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif',
        controlHeight: 36,
      },
      components: {
        Card: { headerFontSize: 15 },
        Table: { headerBg: "#f8f9fb" },
      },
    }}
  >
    <AntApp>
      <Installer />
    </AntApp>
  </ConfigProvider>,
);
