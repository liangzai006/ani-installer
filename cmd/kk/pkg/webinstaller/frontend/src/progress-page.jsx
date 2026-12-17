import React, { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { Alert, App, Button, Card, Progress, Space, Spin, Steps, Table, Tag } from "antd";
import { api, errorMessage } from "./api.js";
import { stageNames, stepLabel, stepModule } from "./steps.js";

const colors = { Running: "processing", Succeeded: "success", Failed: "error", Pending: "default" };
const labels = { Running: "执行中", Succeeded: "已完成", Failed: "失败", Pending: "等待中" };
const stepStatus = { Running: "process", Succeeded: "finish", Failed: "error", Pending: "wait" };

function Status({ value, skipped }) {
  return <Tag color={skipped ? "default" : colors[value]}>{skipped ? "已跳过" : labels[value] || value}</Tag>;
}

export function useRun(id) {
  const [run, setRun] = useState(null);
  const [error, setError] = useState(null);
  const [disconnected, setDisconnected] = useState(false);
  const reconcile = useRef(() => {});
  const logListeners = useRef(new Set());
  const refresh = useCallback(() => reconcile.current(), []);
  const watchLog = useCallback((listener) => {
    logListeners.current.add(listener);
    return () => logListeners.current.delete(listener);
  }, []);

  useEffect(() => {
    if (!id) return;
    let closed = false;
    let inFlight = false;
    let pending = false;
    let timer;

    async function sync() {
      timer = undefined;
      inFlight = true;
      try {
        const next = await api.getRun(id);
        if (!closed) {
          setRun(next);
          setError(null);
        }
      } catch (error) {
        if (!closed) setError(error);
      } finally {
        inFlight = false;
        if (pending && !closed) {
          pending = false;
          schedule();
        }
      }
    }

    function schedule() {
      if (closed) return;
      if (inFlight) pending = true;
      else if (timer === undefined) timer = setTimeout(sync, 100);
    }

    reconcile.current = schedule;
    sync();
    const events = new EventSource(`/api/v1/runs/${encodeURIComponent(id)}/events`);
    events.onopen = () => { setDisconnected(false); schedule(); };
    events.onerror = (event) => {
      if (!event.data) setDisconnected(true);
      schedule();
    };
    for (const type of ["snapshot", "module.started", "module.finished", "node.result", "heartbeat"]) {
      events.addEventListener(type, schedule);
    }
    events.addEventListener("log", ({ data }) => {
      const { step } = JSON.parse(data);
      for (const listener of logListeners.current) listener(step);
    });

    return () => {
      closed = true;
      clearTimeout(timer);
      events.close();
    };
  }, [id]);

  return { run, error, disconnected, refresh, watchLog };
}

const runningStages = () => stageNames.map((_, index) => ({ number: index + 1, status: "Pending", steps: [] }));

function StepLog({ id, step, watchLog, follow }) {
  const offset = useRef(0);
  const [content, setContent] = useState("");
  const [error, setError] = useState("");

  const viewport = useRef(null);
  useLayoutEffect(() => {
    if (!follow) return;
    const log = viewport.current;
    if (step.status !== "Succeeded") log.scrollTop = log.scrollHeight;
    log.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [content, follow, step.startedAt, step.status]);

  useEffect(() => {
    let closed = false;
    let reading = false;
    let timer;
    async function read() {
      if (reading) return;
      clearTimeout(timer);
      reading = true;
      try {
        const page = await api.logs(id, step.id, offset.current);
        if (closed) return;
        const advanced = page.nextOffset > offset.current;
        offset.current = page.nextOffset;
        if (page.content) setContent((log) => log + page.content);
        setError("");
        if (!page.done) timer = setTimeout(read, advanced ? 0 : 1000);
      } catch (error) {
        if (closed) return;
        setError(errorMessage(error));
        if (step.status === "Running") timer = setTimeout(read, 1000);
      } finally {
        reading = false;
      }
    }
    const stopWatching = watchLog((stepID) => { if (step.id === stepID) read(); });
    read();
    return () => { closed = true; clearTimeout(timer); stopWatching(); };
  }, [id, step.id, step.status, step.startedAt, watchLog]);

  return <>
    {error && <Alert type="error" showIcon message={error} className="space-bottom" />}
    <pre ref={viewport} className="step-log">{content || (step.status === "Running" ? "等待日志输出…" : "暂无日志")}</pre>
  </>;
}

export function ProgressPage({ runID, run, refresh, watchLog, disconnected, error, onEdit, onViewResult }) {
  const { message, modal } = App.useApp();
  const [selectedStage, setSelectedStage] = useState(null);
  const [historyID, setHistoryID] = useState(null);
  const [action, setAction] = useState("");
  const state = run?.state;
  const stages = state?.stages || runningStages();
  const currentStage = stages.find((stage) => stage.status === "Running" || stage.status === "Failed")
    || stages.find((stage) => stage.status === "Pending") || stages.at(-1);
  const stage = stages.find((stage) => stage.number === selectedStage) || currentStage;
  const activeStep = currentStage.steps.find((item) => item.status === "Running" || item.status === "Failed");
  useEffect(() => {
    setSelectedStage(null);
    setHistoryID(null);
  }, [currentStage.number, activeStep?.id, activeStep?.startedAt]);
  const expanded = [...new Set([stage.number === currentStage.number && activeStep?.id, historyID].filter(Boolean))];
  const editable = state?.status === "Failed" && !run?.active && currentStage.number <= 2;
  const historical = state && state.stages[0].steps.length === 0;
  const allSteps = stages.flatMap((item) => item.steps);
  const doneCount = allSteps.filter((item) => item.status === "Succeeded").length;
  const totalCount = allSteps.length;
  const percent = totalCount ? Math.round((100 * doneCount) / totalCount) : 0;

  async function request(name, execute) {
    setAction(name);
    try {
      await execute();
    } catch (error) {
      message.error(errorMessage(error));
    } finally {
      setAction("");
      refresh();
    }
  }

  return <>
    {disconnected && <Alert type="warning" showIcon message="实时连接已断开，正在重连" className="space-bottom" />}
    {error && <Alert type="error" showIcon message={errorMessage(error)} className="space-bottom"
      action={error.code === "run_not_found" ? <Button href="/">返回安装配置</Button> : <Button onClick={refresh}>重新加载</Button>} />}
    {run?.active && run.cancellationRequested && <Alert type="warning" showIcon message="已请求停止，远端操作是否结束待确认" className="space-bottom" />}
    {state?.error && <Alert type="error" showIcon message={errorMessage(state.error)} className="space-bottom" />}
    <Card className="progress-card" title={totalCount ? `安装阶段 · ${doneCount} / ${totalCount}` : "安装阶段"} extra={<Space>
      {run?.active && !run.cancellationRequested && <Button danger loading={action === "stop"} disabled={Boolean(action)} onClick={() => modal.confirm({
        title: "请求停止安装？",
        content: "正在执行的远端操作可能仍会继续。",
        okText: "请求停止",
        cancelText: "返回",
        onOk: () => request("stop", () => api.stop(runID)),
      })}>停止安装</Button>}
      {editable && <Button onClick={onEdit}>修改配置</Button>}
      {state?.status === "Failed" && !run.active && <Button type="primary" loading={action === "resume"}
        disabled={Boolean(action)} onClick={() => request("resume", () => api.resume(runID))}>继续安装</Button>}
      {onViewResult && <Button onClick={onViewResult}>查看安装结果</Button>}
    </Space>}>
      {totalCount > 0 && (
        <div style={{ flexShrink: 0, marginBottom: 10 }}>
          <Progress
            percent={percent}
            status={state?.status === "Failed" ? "exception" : state?.status === "Succeeded" ? "success" : "active"}
          />
        </div>
      )}
      <div className="steps-scroll install-stages">
        <Steps responsive={false} current={stage.number - 1} onChange={(index) => { setSelectedStage(index + 1); setHistoryID(null); }} size="small"
          items={stages.map((item) => ({ title: (historical && ["配置校验", "环境预检"][item.number - 1]) || stageNames[item.number - 1], status: stepStatus[item.status] }))} />
      </div>
      {!state ? <div className="loading">{!error && <Spin />}</div> : (
        <Table key={stage.number} size="small" rowKey="id" pagination={false} dataSource={stage.steps} scroll={{ x: 650, y: "100%" }}
          locale={{ emptyText: "该阶段没有步骤日志" }}
          expandable={{
            showExpandColumn: false,
            expandedRowKeys: expanded,
            rowExpandable: (item) => item.status !== "Pending" && !item.skipped,
            expandedRowRender: (item) => expanded.includes(item.id) && <>
              {stepModule(item.id) && <div className="muted">{stepModule(item.id)}</div>}
              {item.nodes?.length > 0 && <Space wrap>{item.nodes.map((node) =>
                <span key={node.name}>{node.name} <Status value={node.status} skipped={node.skipped} /></span>
              )}</Space>}
              <StepLog key={runID + item.id} id={runID} step={item} watchLog={watchLog} follow={item.id === (historyID || activeStep?.id)} />
            </>,
          }}
          columns={[
            { title: "步骤", render: (_, item) => stepLabel(item.id) },
            { title: "状态", width: 108, render: (_, item) => <Status value={item.status} skipped={item.skipped} /> },
            { title: "说明", render: (_, item) => item.skipReason || item.error?.code || "—" },
            { title: "操作", width: 185, render: (_, item) => {
              if (item.skipped || item.status === "Pending" || item.status === "Running") return null;
              const automatic = activeStep?.id === item.id;
              return <Space>
                {!automatic && <Button size="small" onClick={() => setHistoryID(historyID === item.id ? null : item.id)}>
                  {historyID === item.id ? "收起日志" : "查看日志"}
                </Button>}
                {item.status === "Failed" && !run.active && item.safeRetry &&
                  <Button size="small" loading={action === "retry"} disabled={Boolean(action)}
                    onClick={() => request("retry", () => api.retry(runID, item.id))}>重试此步骤</Button>}
              </Space>;
            } },
          ]} />
      )}
    </Card>
  </>;
}
