import React, { useEffect, useLayoutEffect, useRef, useState } from "react";
import {
  Alert, App, Button, Card, Checkbox, Descriptions, Flex, Input, Modal, Popconfirm,
  Progress, Result, Space, Spin, Steps, Table, Tag, Typography,
} from "antd";
import { api, errorMessage } from "./api.js";
import { gpuOptions } from "./nodes.jsx";

const stages = ["前置校验", "存储摘除与移出集群", "网络与 ANI 对齐", "节点清理与基线同步"];
const descriptions = {
  R01: "节点安全与连通性预检", R02: "核对集群节点信息", R03: "KCN 缩容拓扑预检",
  R04: "Ceph 存储缩容预检", R05: "Ceph OSD 数据迁移与摘除", R06: "驱逐 Pod 并移出节点",
  R07: "KCN 网络对齐", R08: "GPU 插件与调度对齐", R09: "可观测性与采集对齐",
  R10: "节点系统与磁盘清理、基线更新",
};
const stateText = { Pending: "待执行", Running: "执行中", Succeeded: "已完成", Failed: "失败" };
const color = { Pending: "default", Running: "processing", Succeeded: "success", Failed: "error" };
const stepStatus = { Running: "process", Succeeded: "finish", Failed: "error", Pending: "wait" };
const stateTag = (s) => s.skipped ? <Tag>已跳过</Tag> : <Tag color={color[s.status]}>{stateText[s.status]}</Tag>;

function formatMigration(bytes) {
  const mb = (bytes || 0) / (1024 * 1024);
  return mb >= 1024 ? `${(mb / 1024).toFixed(2)} GB` : `${mb.toFixed(2)} MB`;
}

export function DeleteNodeConfirm({ clusterUID, preview, onCancel, onStart }) {
  const { message } = App.useApp();
  const [name, setName] = useState("");
  const [skipNodeCleanup, setSkip] = useState(false);
  const [busy, setBusy] = useState(false);
  const { node, address, ip, gpu, workloadPods, remainingWorkers } = preview;

  const hasStorage = preview.hasCeph || preview.cephDevices?.length > 0;

  async function confirm() {
    if (name !== node || busy) return;
    setBusy(true);
    try {
      const { id } = await api.startDeleteNode({ clusterUID, node, skipNodeCleanup });
      onStart(id);
    } catch (e) {
      message.error(errorMessage(e));
      setBusy(false);
    }
  }

  return (
    <Modal open title="确认删除节点" width={680} centered maskClosable={false} closable={!busy}
      onCancel={busy ? undefined : onCancel} onOk={confirm} confirmLoading={busy}
      cancelText="取消" cancelButtonProps={{ disabled: busy }} okText="确认删除节点"
      okButtonProps={{ danger: true, disabled: name !== node || busy }}>
      <Space direction="vertical" className="full-width" size="middle">
        <Descriptions size="small" bordered column={2} items={[
          { key: "node", label: "节点名", children: node },
          { key: "gpu", label: "加速卡", children: gpuOptions.find((g) => g.value === gpu)?.label || gpu || "无 GPU" },
          { key: "ssh", label: "SSH 地址", children: address },
          { key: "ip", label: "内网 IP", children: ip },
          { key: "pods", label: "运行业务 Pod", children: workloadPods },
          { key: "workers", label: "剩余可调度 Worker", children: remainingWorkers },
          ...(hasStorage ? [
            { key: "devices", label: "已纳管 Ceph 磁盘", span: 2, children: preview.cephDevices?.join("、") || "无声明磁盘" },
            { key: "migration", label: "待迁移 Ceph 数据", children: formatMigration(preview.cephMigrateBytes) },
            { key: "remaining", label: "剩余 Ceph 节点", children: `${preview.remainingCephNodes}（最少需要 ${preview.cephMinNodes}）` },
          ] : []),
        ]} />
        {hasStorage && <Alert type="warning" showIcon message="将先自动迁移并摘除 Ceph OSD，再驱逐 Pod 并移出节点"
          description={<>迁移耗时取决于数据量。{skipNodeCleanup
            ? "已选择跳过节点侧清理，磁盘和 /var/lib/rook 将保留。"
            : preview.cephDevices?.length > 0
              ? "移出后将自动擦除上述磁盘的 BlueStore 盘头并删除 /var/lib/rook，操作不可撤销。"
              : "未声明磁盘路径，不会擦除磁盘。"}</>} />}
        <Alert type="error" showIcon message="删除操作不可撤销，请先备份数据"
          description="将驱逐业务 Pod 并移出节点。未受控制器管理的 Pod 和 emptyDir 数据可能丢失，业务可能中断。" />
        <Checkbox checked={skipNodeCleanup} disabled={busy} onChange={(e) => setSkip(e.target.checked)}>
          节点已离线或无法 SSH，跳过节点侧清理
        </Checkbox>
        {skipNodeCleanup && <Alert type="warning" showIcon message="节点侧配置将保留。请保持节点隔离，重新联网前手动清理，避免自动重新入群。" />}
        <label>请输入完整节点名 <Typography.Text strong copyable>{node}</Typography.Text> 以确认
          <Input className="space-top" autoComplete="off" disabled={busy} value={name}
            onChange={(e) => setName(e.target.value)} placeholder="输入节点名" />
        </label>
      </Space>
    </Modal>
  );
}

function DeleteLog({ id, step, stream, follow }) {
  const [text, setText] = useState("");
  const pane = useRef(null);
  useLayoutEffect(() => {
    if (!follow || !pane.current) return;
    if (step.status !== "Succeeded") pane.current.scrollTop = pane.current.scrollHeight;
    pane.current.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [text, follow, step.status]);

  useEffect(() => {
    const controller = new AbortController();
    let offset = 0, loading = false, pending = false;
    setText("");
    // SSE signals new data. Read from the last byte offset across reconnects.
    async function read() {
      if (loading) { pending = true; return; }
      loading = true;
      try {
        do {
          pending = false;
          const page = await api.deleteNodeLogs(id, step.id, offset, controller.signal);
          if (controller.signal.aborted) return;
          if (page.content) setText((prev) => prev + page.content);
          if (page.done || (page.nextOffset === offset && !pending)) break;
          offset = page.nextOffset;
        } while (!controller.signal.aborted);
      } catch (e) {
        if (!controller.signal.aborted) setText(errorMessage(e));
      } finally { loading = false; }
    }
    const line = (e) => { if (JSON.parse(e.data).step === step.id) read(); };
    read();
    stream?.addEventListener("log", line);
    stream?.addEventListener("open", read);
    return () => {
      controller.abort();
      stream?.removeEventListener("log", line);
      stream?.removeEventListener("open", read);
    };
  }, [id, step.id, step.status, stream]);
  return <pre ref={pane} className="step-log">{text || (step.status === "Running" ? "等待日志输出…" : "暂无日志")}</pre>;
}

function DeleteProgress({ run, stream }) {
  const [selection, select] = useState(null);
  const [history, setHistory] = useState(null);
  const steps = run.stages.flatMap((s) => s.steps);
  const count = steps.filter((s) => s.status === "Succeeded").length;
  const current = run.stages.find((s) => s.status !== "Succeeded") || run.stages.at(-1);
  const stage = run.stages.find((s) => s.number === selection) || current;
  const active = current.steps.find((s) => s.status === "Running" || s.status === "Failed");
  useEffect(() => { select(null); setHistory(null); }, [current.number, active?.id, active?.status]);
  const expanded = [stage === current && active?.id, history].filter(Boolean);
  return (
    <Card className="progress-card" title={<Space wrap><span>删除阶段 · {count} / {steps.length}</span>{stateTag(run)}</Space>}>
      <div style={{ flexShrink: 0, marginBottom: 10 }}>
        <Progress percent={Math.round(100 * count / steps.length)} status={run.status === "Failed" ? "exception" : "active"} />
      </div>
      <div className="steps-scroll">
        <Steps responsive={false} size="small" current={stage.number - 1}
          onChange={(index) => { select(index + 1); setHistory(null); }}
          items={run.stages.map((s) => ({ title: stages[s.number - 1], status: stepStatus[s.status] }))} />
      </div>
      <Table key={stage.number} size="small" rowKey="id" pagination={false} dataSource={stage.steps}
        scroll={{ x: 650, y: "100%" }}
        expandable={{
          showExpandColumn: false,
          expandedRowKeys: expanded,
          rowExpandable: (s) => s.status !== "Pending" && !s.skipped,
          expandedRowRender: (s) => expanded.includes(s.id) &&
            <DeleteLog id={run.id} step={s} stream={stream} follow={s.id === (history || active?.id)} />,
        }}
        columns={[
          { title: "步骤", render: (_, s) => s.id + "　" +
            (s.id === "R10" && run.skipNodeCleanup ? "跳过节点清理，仅更新基线" : descriptions[s.id]) },
          { title: "状态", width: 108, render: (_, s) => stateTag(s) },
          { title: "节点", render: (_, s) => s.nodes?.length ? <Space size={[4, 4]} wrap>
            {s.nodes.map((n) => <Tag color={color[n.status]} key={n.name}>{n.name} · {n.skipped ? "跳过" : stateText[n.status]}</Tag>)}
          </Space> : "—" },
          { title: "操作", width: 120, render: (_, s) => s.status === "Succeeded" && !s.skipped &&
            <Button size="small" onClick={() => setHistory(s.id === history ? null : s.id)}>
              {history === s.id ? "收起日志" : "查看日志"}
            </Button> },
        ]} />
    </Card>
  );
}

export function DeleteNodePage({ id, onBack }) {
  const { message } = App.useApp();
  const [run, setRun] = useState(null);
  const [stream, setStream] = useState(null);
  const [offline, setOffline] = useState(false);
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);
  const [busy, setBusy] = useState(false);
  const [stopping, setStopping] = useState(false);
  useEffect(() => {
    let closed = false, source;
    setOffline(false);
    setError("");
    function update(next) {
      if (closed) return;
      setRun(next);
      if (next.status !== "Running") {
        source?.close();
        setStream(null);
        setOffline(false);
        setStopping(false);
      }
    }
    api.getDeleteNodeRun(id).then((current) => {
      if (closed) return;
      update(current);
      if (current.status !== "Running") return;
      source = api.deleteNodeEvents(id);
      setStream(source);
      source.onopen = () => setOffline(false);
      source.onerror = () => setOffline(true);
      source.addEventListener("snapshot", (e) => update(JSON.parse(e.data)));
    }).catch((e) => { if (!closed) setError(errorMessage(e)); });
    return () => { closed = true; source?.close(); };
  }, [id, attempt]);

  async function stop() {
    setStopping(true);
    try { await api.stopDeleteNode(id); }
    catch (e) { message.error(errorMessage(e)); setStopping(false); }
  }
  async function resume() {
    setBusy(true);
    try {
      await api.resumeDeleteNode(id);
      setRun(null);
      setAttempt((n) => n + 1);
    } catch (e) { message.error(errorMessage(e)); }
    finally { setBusy(false); }
  }

  return (
    <main className="installer-shell">
      <Flex align="center" justify="space-between" wrap gap={12} style={{ marginBottom: 22, flexShrink: 0 }}>
        <Typography.Title level={2} style={{ margin: 0 }}>删除节点{run && " · " + run.node}</Typography.Title>
        <Space wrap>
          {run?.status === "Running" && <Popconfirm title="停止删除？迁移等待可中断，其他操作将在当前模块结束后停止。" onConfirm={stop}>
            <Button danger disabled={stopping}>{stopping ? "正在停止…" : "停止删除"}</Button>
          </Popconfirm>}
          {run?.status === "Failed" && run.locked &&
            <Button type="primary" loading={busy} onClick={resume}>继续删除（断点续跑）</Button>}
          <Button onClick={onBack}>返回集群</Button>
        </Space>
      </Flex>
      {error && <Alert type="error" message={error} showIcon />}
      {offline && <Alert className="space-bottom" type="warning" showIcon message="实时连接中断，正在重连…" />}
      {!run && !error && <div className="loading"><Spin /></div>}
      {run?.status === "Failed" && <Alert type="error" showIcon className="space-bottom" style={{ flexShrink: 0 }}
        message={run.error?.code === "interrupted" ? "删除已中断" : "删除失败，请查看步骤日志"}
        description={run.locked ? "已锁定目标节点和清理选项，继续删除将跳过已完成的步骤。" : "尚未执行驱逐，请返回集群重新发起删除。"} />}
      {run && (run.status === "Succeeded" ?
        <Result status="success" title={`节点 ${run.node} 已移出集群`}
          subTitle={run.skipNodeCleanup ? "基线已更新。节点侧清理已跳过，请在重新联网前手动清理。" : "节点清理完成，集群基线已更新。"}
          extra={<Button type="primary" onClick={onBack}>返回集群</Button>} /> :
        <DeleteProgress run={run} stream={stream} />)}
    </main>
  );
}
