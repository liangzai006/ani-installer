import React, { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import {
  Alert, App, Badge, Button, Card, Collapse, Descriptions, Empty, Form, Input, Modal,
  Popconfirm, Progress, Result, Select, Space, Spin, Steps, Switch, Table, Tag, Tooltip, Typography,
} from "antd";
import { api, errorMessage, fieldMessage } from "./api.js";
import { parse } from "yaml";
import { NodeAuthenticationFields, NodeEditor, gpuOptions, nodeConfig } from "./nodes.jsx";
import { BatchNodeEditor as BatchNodeModal } from "./nodes-batch.jsx";
import { ArtifactPicker } from "./artifact-picker.jsx";

const stages = ["新节点连通性", "环境与拓扑预检", "系统依赖与运行时", "节点入群与网络对齐", "ANI 能力与存储纳管"];
const descriptions = [
  "新增节点 SSH", "配置、集群身份、系统与加速卡", "KCN 网络预检", "节点环境", "Ceph 裸盘安全检查",
  "读取集群状态", "解包离线材料", "新节点软件源与依赖", "节点二进制文件", "操作系统配置",
  "镜像仓库证书", "容器运行时", "拉取镜像", "Kube-vip", "重启 Kubelet",
  "Etcd 状态", "Etcd 证书", "Etcd 二进制文件", "Etcd 成员配置", "Etcd 备份",
  "Kubernetes 二进制文件", "节点入群", "KCN 网络对齐", "HAProxy", "Kubernetes 配置与就绪检查",
  "Ceph 存储扩容与 OSD 就绪", "加速卡资源", "可观测性", "Metrics Server", "Harbor",
  "文件权限", "证书自动续期",
];
const stateText = { Pending: "待执行", Running: "执行中", Succeeded: "已完成", Failed: "失败" };
const color = { Pending: "default", Running: "processing", Succeeded: "success", Failed: "error" };
const stepStatus = { Running: "process", Succeeded: "finish", Failed: "error", Pending: "wait" };
const inherited = "[REDACTED]";
const gpu = (value) => gpuOptions.find((item) => item.value === (value || ""))?.label || value;
const roles = (values) => values.map((v) => <Tag key={v}>{v}</Tag>);
const explain = (e) => e?.fields?.length ? e.fields.map((f) => f.path + " · " + fieldMessage(f)).join("，") : errorMessage(e);
const stateTag = (s) => s.skipped ? <Tag>已跳过</Tag> : <Tag color={color[s.status]}>{stateText[s.status]}</Tag>;

export function ClusterNodesTable({ cluster: c, added = [], className = "", onDelete }) {
  function deleteReason(node) {
    if (node.roles.includes("control-plane") || node.roles.includes("master")) return "不能删除控制面节点";
    if (node.roles.includes("etcd")) return "不能删除 etcd 节点";
    if (node.roles.includes("registry")) return "不能删除镜像仓库节点";
    if (node.roles.length !== 1 || node.roles[0] !== "worker") return "仅可删除纯 Worker";
    if (c.cephAutomatic) return errorMessage({ code: "delete_ceph_in_use" });
    if (node.hasCephMon) return errorMessage({ code: "delete_ceph_mon" });
    if (!c.nodes.some((n) => n.name !== node.name && n.ready && !n.unschedulable && n.roles.includes("worker"))) {
      return errorMessage({ code: "delete_last_worker" });
    }
    if (c.scaleLocked) return errorMessage({ code: "scale_locked" });
    if (c.deleteLocked) return errorMessage({ code: "delete_locked" });
    if (c.activeRunID || c.activeDeleteRunID) return "已有节点任务正在执行";
    return "";
  }
  return (
    <Table size="small" className={className} dataSource={c.nodes} rowKey="name" scroll={{ x: 900 }}
      rowClassName={(n) => added.includes(n.name) ? "scale-added" : ""}
      pagination={c.nodes.length > 10 ? { pageSize: 10 } : false}
      columns={[
        { title: "节点", dataIndex: "name", render: (name) => <Space>{name}{added.includes(name) && <Tag color="green">本次新增</Tag>}</Space> },
        { title: "SSH 地址", dataIndex: "address", render: (address, n) => address || n.ip || "—" },
        { title: "内网 IP", dataIndex: "ip", render: (ip) => ip || "—" },
        { title: "角色", dataIndex: "roles", render: roles },
        { title: "状态", dataIndex: "ready", render: (ready) => <Badge status={ready ? "success" : "error"} text={ready ? "Ready" : "NotReady"} /> },
        { title: "加速卡", dataIndex: "gpu", render: gpu },
        ...(c.ceph.enabled ? [{ title: "已纳管磁盘", dataIndex: "cephDevices", render: (items) => items.join("、") || "—" }] : []),
        ...(onDelete ? [{ title: "操作", width: 86, fixed: "right", render: (_, node) => {
          const reason = deleteReason(node);
          return <Tooltip title={reason}><span>
            <Button type="link" danger disabled={!!reason} onClick={() => onDelete(node)}>删除</Button>
          </span></Tooltip>;
        } }] : []),
      ]} />
  );
}

function Overview({ cluster: c, added = [] }) {
  const ceph = c.ceph;
  return (
    <Card className="section" title={c.clusterName} extra={<Tag color="blue">{c.kubeVersion}</Tag>}>
      <Descriptions size="small" column={{ xs: 1, lg: 2 }} items={[
        { key: "uid", label: "集群 UID", children: <Typography.Text copyable className="mono">{c.clusterUID}</Typography.Text> },
        { key: "ceph", label: "Ceph", children: ceph.enabled ? <Space wrap><Tag color={ceph.phase === "Ready" ? "success" : "warning"}>{ceph.phase || "未知"}</Tag>{ceph.fsid}</Space> : "未启用" },
      ]} />
      <ClusterNodesTable cluster={c} added={added} className="space-top" />
    </Card>
  );
}

function TargetClusterBar({ cluster: c }) {
  const ceph = c.ceph;
  return (
    <Card size="small" className="section">
      <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", flexWrap: "wrap", gap: 12 }}>
        <Space wrap>
          <Typography.Text strong>目标集群：{c.clusterName}</Typography.Text>
          <Tag color="blue">{c.kubeVersion}</Tag>
          <Typography.Text type="secondary">存量 {c.nodes.length} 台节点</Typography.Text>
          <Typography.Text type="secondary">·</Typography.Text>
          <span>Ceph</span>
          {ceph.enabled ? <Tag color={ceph.phase === "Ready" ? "success" : "warning"}>{ceph.phase || "未知"}</Tag> : <Tag>未启用</Tag>}
        </Space>
        <Typography.Text type="secondary" className="mono">UID: {c.clusterUID}</Typography.Text>
      </div>
    </Card>
  );
}

// The form placeholder never crosses the API boundary. Real secrets exist
// only in the baseline or in explicitly entered, in-memory form values.
function payloadNode(node) {
  const result = { ...nodeConfig(node), roles: node.roles };
  const inherit = result.password === inherited;
  if (inherit) delete result.password;
  result.inheritSSH = inherit && !result.privateKey && !result.privateKeyPath;
  return result;
}

function StoragePicker({ cluster, nodes, value, onChange }) {
  const [name, setName] = useState();
  const [choices, setChoices] = useState([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const request = useRef();
  const [login, setLogin] = useState(null);
  const [form] = Form.useForm();
  useEffect(() => {
    setChoices([]);
    setName(undefined);
    setError("");
    setBusy(false);
    return () => request.current?.abort();
  }, [nodes]);
  const candidates = [...cluster.nodes, ...nodes.filter((n) => n.roles.some((role) => role !== "etcd"))];
  const selected = value.find((item) => item.name === name)?.devices || [];

  async function inspect(target, credentials) {
    request.current?.abort();
    const controller = new AbortController();
    request.current = controller;
    setName(target);
    setBusy(true);
    setChoices([]);
    setError("");
    try {
      const host = nodes.find((n) => n.name === target);
      const saved = !host && parse((await api.getConfig()).yaml)?.spec?.hosts?.find((n) => n.name === target);
      const address = host?.address || cluster.nodes.find((n) => n.name === target)?.ip;
      // The existing disk endpoint can reuse masked secrets only for an exact draft target.
      const targetHost = credentials || saved || (host && !payloadNode(host).inheritSSH && nodeConfig(host));
      if (!targetHost) {
        setLogin({ name: target, address });
        form.setFieldsValue({ user: host?.user || cluster.defaultSSH.user, port: host?.port || cluster.defaultSSH.port, auth: "password" });
        return;
      }
      const result = await api.storageDisks([targetHost], controller.signal);
      const found = result.nodes[0];
      if (found.error) throw new Error(found.error);
      const owned = cluster.ceph.nodes.find((item) => item.name === target)?.devices || [];
      const available = found.disks.filter((disk) => !disk.unavailable && disk.size > 0 && /^\/dev\/((sd|vd|xvd|hd)[a-z]+|nvme\d+n\d+|mmcblk\d+)$/.test(disk.name) && !owned.includes(disk.name));
      if (!controller.signal.aborted) setChoices(available.map((d) => ({
        value: d.name, label: [d.name, (d.size / 1024 ** 3).toFixed(1) + " GiB", d.model].filter(Boolean).join(" · "),
      })));
    } catch (e) {
      if (!controller.signal.aborted) setError(explain(e));
    } finally {
      if (!controller.signal.aborted) setBusy(false);
    }
  }

  function select(target, devices) {
    const others = value.filter((v) => v.name !== target);
    onChange(devices.length ? [...others, { name: target, devices }] : others);
  }
  return (
    <Collapse className="section" items={[{
      key: "ceph", label: "追加 Ceph 存储盘（可选）", children: <>
        <Modal title="磁盘探测凭据" open={!!login} onCancel={() => { form.resetFields(); setLogin(null); }} okText="探测" cancelText="取消"
          onOk={() => form.submit()}>
          <p>{login?.name} · {login?.address}　凭据仅用于本次只读探测。</p>
          <Form form={form} layout="vertical" onFinish={(values) => {
            inspect(login.name, nodeConfig({ ...login, ...values }));
            form.resetFields();
            setLogin(null);
          }}><NodeAuthenticationFields form={form} /></Form>
        </Modal>
        <p>选择存量节点或本次新增节点。只列出未纳管的候选裸盘，执行前会再检查签名和分区。</p>
        <Space wrap>
          <Select placeholder="选择存储节点" style={{ width: 240 }} showSearch value={name}
            options={candidates.map((n) => ({ value: n.name, label: n.name + " · " + (n.ip || n.address) }))} onChange={(target) => inspect(target)} />
          <Button disabled={!name} loading={busy} onClick={() => inspect(name)}>重新探测</Button>
          <Select style={{ minWidth: 300 }} mode="multiple" placeholder="选择裸盘" value={selected} options={choices}
            disabled={!name || busy} onChange={(items) => select(name, items)} notFoundContent="没有可用裸盘" />
        </Space>
        {error && <Alert className="space-top" type="error" message={error} />}
        <div className="space-top">{value.flatMap((v) => v.devices.map((d) =>
          <Tag key={v.name + d} closable onClose={() => select(v.name, v.devices.filter((p) => p !== d))}>{v.name} · {d}</Tag>))}</div>
      </>,
    }]} />
  );
}

function Changes({ cluster, workDir, onImport, onStart, visible }) {
  const { message } = App.useApp();
  const [yaml, setYaml] = useState("");
  const [nodes, setNodes] = useState([]);
  const [ceph, setCeph] = useState([]);
  const [artifact, setArtifact] = useState("");
  const [inherit, setInherit] = useState(true);
  const [editor, setEditor] = useState(null);
  const [batch, setBatch] = useState(false);
  const [picker, setPicker] = useState(false);
  const [preview, setPreview] = useState(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const ssh = cluster.defaultSSH;
  const defaults = useMemo(() => inherit ? { user: ssh.user, port: ssh.port, auth: "password", password: inherited, roles: ["worker"], gpu: "" } : {}, [ssh, inherit]);
  const hosts = useMemo(() => [
    ...cluster.nodes.map((h, i) => ({ ...(i === 0 ? defaults : {}), name: h.name, address: h.ip })), ...nodes,
  ], [cluster.nodes, nodes, defaults]);
  const etcd = nodes.filter((n) => n.roles.includes("etcd")).length;
  const even = etcd > 0 && (cluster.etcdCount + etcd) % 2 === 0;
  const request = { clusterUID: cluster.clusterUID, nodes: nodes.map(payloadNode), cephAdditions: ceph, artifact };

  async function submit(fn) {
    setBusy(true);
    setError("");
    try { await fn(); }
    catch (e) { setPreview(null); setError(explain(e)); }
    finally { setBusy(false); }
  }

  function save(items) {
    const updated = [...nodes];
    for (const item of items) {
      if (!item.roles.length || item.roles.some((role) => !["worker", "control-plane", "etcd"].includes(role))) {
        message.error("每台节点至少选择一个扩容角色，不能新增 Registry");
        return;
      }
      const index = editor?.node ? nodes.indexOf(editor.node) : -1;
      if (index >= 0) updated[index] = item;
      else updated.push(item);
    }
    if (editor?.node) setCeph(ceph.filter((v) => v.name !== editor.node.name));
    setNodes(updated);
    setBatch(false);
    setEditor(null);
  }

  if (!visible) return null;
  if (!cluster.hasBaseline) return (
    <Card title="导入 CLI 安装基线">
      <Alert type="info" showIcon message="请粘贴首装使用的完整 cluster.yaml。系统会核对集群 UID、版本和节点清单，凭据仅保存在安装机上。" />
      <Input.TextArea className="yaml-editor space-top" value={yaml} onChange={(e) => setYaml(e.target.value)} rows={12} autoComplete="off" spellCheck={false} />
      {error && <Alert type="error" message={error} />}
      <Button className="space-top" type="primary" loading={busy} disabled={!yaml.trim()} onClick={() => submit(async () => {
        await api.saveScaleOutBaseline({ yaml, clusterUID: cluster.clusterUID });
        setYaml("");
        await onImport();
      })}>核对并导入</Button>
    </Card>
  );
  return <>
    <Card className="section" title="新增节点" extra={<Space wrap>
      <Button onClick={() => setBatch(true)}>批量添加</Button>
      <Button type="primary" onClick={() => setEditor({ copy: inherit ? defaults : undefined, title: "添加节点（Add Node）" })}>添加节点</Button>
    </Space>}>
      <Space wrap className="space-bottom">
        <Switch checked={inherit} onChange={setInherit} />
        默认继承存量节点 SSH 凭据
        <Typography.Text type="secondary">{ssh.user} · {ssh.port} · {ssh.auth}</Typography.Text>
      </Space>
      {inherit && <p>密码框中的占位符代表继承认证信息。填写新凭据可覆盖默认值，开关只影响随后添加的节点。</p>}
      <Table size="small" rowKey="name" scroll={{ x: 920 }} dataSource={nodes} pagination={false}
        locale={{ emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={cluster.ceph.enabled ? "仅扩盘时可直接选择下方的 Ceph 存储盘" : "请添加节点"} /> }}
        columns={[
          { title: "名称", dataIndex: "name" },
          { title: "SSH 地址", dataIndex: "address" },
          { title: "内网 IP", render: (_, n) => n.internalAddress || n.address },
          { title: "角色", dataIndex: "roles", render: roles }, { title: "加速卡", dataIndex: "gpu", render: gpu },
          { title: "SSH", render: (_, n) => payloadNode(n).inheritSSH ? "继承" : "自定义" },
          { title: "操作", render: (_, n) => <Space>
            <Button size="small" type="link" onClick={() => setEditor({ node: n })}>编辑</Button>
            <Button size="small" type="link" onClick={() => setEditor({ copy: { ...n, name: "", address: "", internalAddress: "" } })}>复制</Button>
            <Button size="small" type="link" danger onClick={() => { setNodes(nodes.filter((h) => h !== n)); setCeph(ceph.filter((v) => v.name !== n.name)); }}>移除</Button>
          </Space> },
        ]} />
      {even && <Alert type="error" showIcon className="space-top" message={"Etcd 合并后共 " + (cluster.etcdCount + etcd) + " 个成员，请调整为奇数。"} />}
      <NodeEditor node={editor?.node} copyFrom={editor?.copy} title={editor?.title} open={!!editor} names={hosts.map((h) => h.name)}
        onCancel={() => setEditor(null)} onSave={(item) => save([item])} />
      <BatchNodeModal open={batch} hosts={hosts} namePrefix="node" parseAddresses={api.parseAddresses}
        onCancel={() => setBatch(false)} onSave={(result) => save(result.nodes)} />
    </Card>
    {cluster.ceph.enabled && <StoragePicker cluster={cluster} nodes={nodes} value={ceph} onChange={setCeph} />}
    <Card className="section" title="离线材料">
      <Space.Compact block>
        <Input value={artifact} allowClear placeholder="已有解包材料时可留空，否则选择安装机上的离线包" onChange={(e) => setArtifact(e.target.value)} />
        <Button onClick={() => setPicker(true)}>选择离线包</Button>
      </Space.Compact>
      <ArtifactPicker open={picker} initialDirectory={workDir} browse={api.files} onCancel={() => setPicker(false)}
        onSelect={(path) => { setArtifact(path); setPicker(false); }} />
    </Card>
    {error && <Alert showIcon message={error} type="error" />}
    <div className="wizard-actions">
      <Button type="primary" loading={busy} disabled={even || (!nodes.length && !ceph.length)}
        onClick={() => submit(async () => setPreview({ diff: await api.validateScaleOut(request), request }))}>校验并预览变更</Button>
    </div>
    <Modal open={!!preview} title="确认扩容变更" okText="开始扩容" cancelText="返回修改" confirmLoading={busy}
      onCancel={() => setPreview(null)} onOk={() => submit(async () => {
        const result = await api.startScaleOut(preview.request);
        setPreview(null);
        onStart(result.id);
      })}>
      {preview && <>
        <Typography.Title level={5}>存量 {preview.diff.existing} 台 → 新增 +{preview.diff.added.length} 台 · Ceph 裸盘 +{preview.diff.disks} 块</Typography.Title>
        {nodes.map((n) => <p key={n.name}>{n.name} · {n.address} · {gpu(n.gpu)} {roles(n.roles)}</p>)}
        {ceph.map((v) => <p key={v.name}>{v.name} · {v.devices.join("、")}</p>)}
        {!!ceph.length && <Alert showIcon type="warning" message="确认盘上没有需要保留的数据。Rook 将使用所选裸盘创建 OSD。" />}
        <ol>{stages.map((title) => <li key={title}>{title}</li>)}</ol>
      </>}
    </Modal>
  </>;
}

function StepLog({ id, step, stream, follow }) {
  const [content, setContent] = useState("");
  const pane = useRef(null);
  useLayoutEffect(() => {
    if (!follow || !pane.current) return;
    if (step.status !== "Succeeded") pane.current.scrollTop = pane.current.scrollHeight;
    pane.current.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [content, follow, step.status]);
  useEffect(() => {
    const controller = new AbortController();
    let offset = 0, loading = false, pending = false;
    setContent("");
    // SSE wakes the reader. The file offset is authoritative even after reconnect.
    async function read() {
      if (loading) { pending = true; return; }
      loading = true;
      try {
        do {
          pending = false;
          const page = await api.scaleOutLogs(id, step.id, offset, controller.signal);
          if (controller.signal.aborted) return;
          setContent((text) => text + page.content);
          if (page.done || (page.nextOffset === offset && !pending)) break;
          offset = page.nextOffset;
        } while (!controller.signal.aborted);
      } catch (e) {
        if (!controller.signal.aborted) setContent(explain(e));
      } finally { loading = false; }
    }
    const onLine = (event) => { if (JSON.parse(event.data).step === step.id) read(); };
    read();
    stream?.addEventListener("log", onLine);
    stream?.addEventListener("open", read);
    return () => {
      controller.abort();
      stream?.removeEventListener("log", onLine);
      stream?.removeEventListener("open", read);
    };
  }, [id, step.id, step.status, stream]);
  return <pre ref={pane} className="step-log">{content || (step.status === "Running" ? "等待日志输出…" : "暂无日志")}</pre>;
}

function ScaleProgress({ run, stream, onEdit, onResume, onStop }) {
  const [selectedStage, setSelectedStage] = useState(null);
  const [historyID, setHistoryID] = useState(null);
  const steps = run.stages.flatMap((s) => s.steps);
  const count = steps.filter((s) => s.status === "Succeeded").length;
  const percent = steps.length ? Math.round((100 * count) / steps.length) : 0;
  const currentStage = run.stages.find((s) => s.status === "Running" || s.status === "Failed")
    || run.stages.find((s) => s.status === "Pending") || run.stages.at(-1);
  const stage = run.stages.find((s) => s.number === selectedStage) || currentStage;
  const activeStep = currentStage.steps.find((s) => s.status === "Running" || s.status === "Failed");
  useEffect(() => {
    setSelectedStage(null);
    setHistoryID(null);
  }, [currentStage.number, activeStep?.id]);
  const expanded = [...new Set([stage.number === currentStage.number && activeStep?.id, historyID].filter(Boolean))];

  return <>
    {run.status === "Failed" && <Alert type="error" showIcon className="space-bottom" style={{ flexShrink: 0 }}
      message={run.error?.code === "interrupted" ? "扩容已中断" : "扩容失败，请查看步骤日志"}
      description={run.locked ? "已锁定扩容请求，续跑将跳过成功步骤。" : "尚未开始系统安装，可返回修改节点和磁盘。"} />}
    <Card
      className="progress-card"
      title={<Space wrap><span>{`扩容阶段 · ${count} / ${steps.length}`}</span>{stateTag(run)}</Space>}
      extra={<Space>
        {run.status === "Running" ? <Popconfirm title="在当前模块结束后停止扩容？" onConfirm={onStop}>
          <Button danger>停止扩容</Button>
        </Popconfirm> : run.locked ? <Button type="primary" onClick={onResume}>继续扩容（断点续跑）</Button>
          : <Button type="primary" onClick={onEdit}>返回修改配置</Button>}
      </Space>}
    >
      <div style={{ flexShrink: 0, marginBottom: 10 }}>
        <Progress
          percent={percent}
          status={run.status === "Failed" ? "exception" : run.status === "Succeeded" ? "success" : "active"}
        />
      </div>
      <div className="steps-scroll">
        <Steps responsive={false} size="small" current={stage.number - 1}
          onChange={(index) => { setSelectedStage(index + 1); setHistoryID(null); }}
          items={run.stages.map((item) => ({ title: stages[item.number - 1], status: stepStatus[item.status] }))} />
      </div>
      <Table key={stage.number} size="small" rowKey="id" pagination={false} dataSource={stage.steps} scroll={{ x: 650, y: "100%" }}
        locale={{ emptyText: "该阶段没有步骤" }}
        expandable={{
          showExpandColumn: false,
          expandedRowKeys: expanded,
          rowExpandable: (step) => step.status !== "Pending" && !step.skipped,
          expandedRowRender: (step) => expanded.includes(step.id) && <>
            {step.nodes?.length > 0 && <Space wrap className="space-bottom">{step.nodes.map((n) =>
              <Tag color={color[n.status]} key={n.name}>{n.name} · {n.skipped ? "跳过" : stateText[n.status]}</Tag>
            )}</Space>}
            <StepLog key={run.id + step.id} id={run.id} step={step} stream={stream} follow={step.id === (historyID || activeStep?.id)} />
          </>,
        }}
        columns={[
          { title: "步骤", render: (_, step) => step.id + "　" + descriptions[Number(step.id.slice(1)) - 1] },
          { title: "状态", width: 108, render: (_, step) => stateTag(step) },
          { title: "节点", render: (_, step) => step.nodes?.length ? <Space size={[4, 4]} wrap>{step.nodes.map((n) =>
            <Tag color={color[n.status]} key={n.name}>{n.name} · {n.skipped ? "跳过" : stateText[n.status]}</Tag>
          )}</Space> : "—" },
          { title: "操作", width: 120, render: (_, step) => {
            if (step.skipped || step.status === "Pending" || step.status === "Running") return null;
            if (activeStep?.id === step.id && stage.number === currentStage.number) return null;
            return <Button size="small" onClick={() => setHistoryID(historyID === step.id ? null : step.id)}>
              {historyID === step.id ? "收起日志" : "查看日志"}
            </Button>;
          } },
        ]} />
    </Card>
  </>;
}

export function ScaleOutPage({ initial: cluster, workDir, onChange, onBack }) {
  const { message } = App.useApp();
  const [watch, setWatch] = useState({ id: cluster.activeRunID || cluster.lastRunID });
  const { id } = watch;
  const [run, setRun] = useState(null);
  const [stream, setStream] = useState(null);
  const [offline, setOffline] = useState(false);
  const [error, setError] = useState("");
  const finished = run?.status === "Succeeded";
  async function refresh() {
    const latest = await api.clusterStatus();
    if (!latest.ready || latest.clusterUID !== cluster.clusterUID) throw new Error("无法读取原集群的最新状态");
    onChange(latest);
  }
  useEffect(() => {
    if (!id) return;
    let closed = false;
    let source;
    setOffline(false);
    setError("");
    function update(next) {
      if (closed) return;
      setRun(next);
      if (next.status !== "Running") {
        source?.close();
        setStream(null);
        refresh().catch((e) => setError(explain(e)));
      }
    }
    api.getScaleOutRun(id).then((current) => {
      if (closed) return;
      update(current);
      if (current.status !== "Running") return;
      source = api.scaleOutEvents(id);
      setStream(source);
      source.onopen = () => setOffline(false);
      source.onerror = () => setOffline(true);
      source.addEventListener("snapshot", (e) => update(JSON.parse(e.data)));
    }).catch((e) => setError(explain(e)));
    return () => { closed = true; source?.close(); };
  }, [watch]);
  function start(runID) {
    onChange({ ...cluster, activeRunID: runID, lastRunID: runID });
    setRun(null);
    setWatch({ id: runID });
  }
  async function resume() {
    try {
      await api.resumeScaleOut(id);
      start(id);
    } catch (e) { message.error(explain(e)); }
  }
  function edit() { setRun(null); setWatch({ id: "" }); setError(""); }
  return (
    <main className="installer-shell scale-out">
      <style>{`.scale-out .scale-added td { background: #f0fff4; }
        body:has(.scale-out) .ant-modal .ant-checkbox-wrapper:has(input[value="registry"]) { display: none; }`}</style>
      <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 12, marginBottom: 22, flexShrink: 0 }}>
        <Typography.Title level={2} style={{ margin: 0 }}>扩容节点</Typography.Title>
        <Button onClick={onBack}>返回</Button>
      </div>
      <div className="steps-scroll">
        <Steps responsive={false} size="small" current={finished ? 2 : id ? 1 : 0}
          items={["配置扩容与确认", "扩容进度", "扩容完成"].map((title) => ({ title }))} />
      </div>
      {offline && <Alert type="warning" showIcon message="实时连接已断开，正在自动重连" />}
      {error && <Alert type="error" showIcon message={error} />}
      {finished && <Result status="success" title="扩容完成" subTitle={"新增节点 " + run.diff.added.length + " 台，新增 Ceph 盘 " + run.diff.disks + " 块"} />}
      {!id && !finished && <TargetClusterBar cluster={cluster} />}
      {finished && <Overview cluster={cluster} added={run?.diff.added} />}
      {!finished && <Changes visible={!id} cluster={cluster} workDir={workDir} onImport={refresh} onStart={start} />}
      {id && !run && !error && <Spin />}
      {run && !finished && <ScaleProgress run={run} stream={stream} onEdit={edit} onResume={resume}
        onStop={() => api.stopScaleOut(id).then(() => message.info("正在等待当前模块结束")).catch((e) => message.error(explain(e)))} />}
      {finished && <div className="wizard-actions"><Button onClick={onBack}>返回</Button><Button type="primary" onClick={edit}>继续扩容</Button></div>}
    </main>
  );
}
