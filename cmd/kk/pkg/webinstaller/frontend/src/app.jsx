import React, { useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { Alert, App, Badge, Button, Card, ConfigProvider, Descriptions, Result, Space, Spin, Steps, Tag, Typography } from "antd";
import zhCN from "antd/locale/zh_CN";
import { parse } from "yaml";
import { api, errorMessage } from "./api.js";
import { ConfigPage } from "./config-page.jsx";
import { gpuOptions } from "./nodes.jsx";
import { ProgressPage, useRun } from "./progress-page.jsx";
import { ClusterNodesTable, ScaleOutPage } from "./scale-out-page.jsx";
import { DeleteNodeConfirm, DeleteNodePage } from "./delete-node-page.jsx";
import "./style.css";

const titles = ["安装配置", "安装进度", "完成"];
const views = new Set(["home", "cluster", "scale-out", "delete-node", "install"]);

function openRun(id) {
  window.history.replaceState(null, "", `/runs/${encodeURIComponent(id)}`);
}

function initialView() {
  const hash = window.location.hash.replace(/^#/, "");
  return views.has(hash) ? hash : "home";
}

function aniLinks(yaml) {
  let ani;
  try { ani = parse(yaml)?.spec?.ani; } catch { ani = null; }
  return [
    ["Console", ani?.public?.consoleURL],
    ["Boss", ani?.public?.bossURL],
    ["推理入口", ani?.inference?.gateway?.publicBaseURL],
  ];
}

function renderLink(value) {
  return value && value !== "[REDACTED]" ? (
    /^https?:\/\//i.test(value) ? <Typography.Link href={value} target="_blank" rel="noreferrer">{value}</Typography.Link> : value
  ) : "未配置";
}

function gpuSummary(nodes) {
  const counts = {};
  let total = 0;
  for (const n of nodes) {
    if (!n.gpu) continue;
    total++;
    const label = gpuOptions.find((item) => item.value === n.gpu)?.label || n.gpu;
    counts[label] = (counts[label] || 0) + 1;
  }
  if (!total) return "无 GPU 节点";
  const types = Object.entries(counts).map(([k, v]) => (Object.keys(counts).length > 1 ? `${k} ×${v}` : k)).join("、");
  return `${total} 台节点（${types}）`;
}

function ResultPage({ yaml, onViewRun, onCluster, onScale }) {
  return (
    <Result
      status="success"
      title="集群安装完成"
      extra={<Space wrap>
        <Button onClick={onViewRun}>查看安装进度</Button>
        {onCluster && <Button onClick={onCluster}>进入集群</Button>}
        {onScale && <Button type="primary" onClick={onScale}>扩容节点</Button>}
      </Space>}
    >
      <Descriptions bordered column={1} items={aniLinks(yaml).map(([label, value]) => ({
        key: label,
        label,
        children: renderLink(value),
      }))} />
    </Result>
  );
}

function ClusterHomePage({ cluster, hasRun, onEnter, onInstall }) {
  const readyCount = cluster.nodes.filter((n) => n.ready).length;
  const ceph = cluster.ceph;
  return (
    <main className="installer-shell">
      <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 12, marginBottom: 22 }}>
        <Typography.Title level={2} style={{ margin: 0 }}>ANI 集群管理</Typography.Title>
        <Button onClick={onInstall}>{hasRun ? "查看安装记录" : "查看安装配置"}</Button>
      </div>
      <Alert className="section" type="info" showIcon message="已检测到本机存在运行中的 Kubernetes 集群，可进入查看节点详情或执行集群扩容。" />
      <Card
        className="section"
        style={{ borderColor: "#d6e4ff", boxShadow: "0 2px 10px rgba(36, 93, 224, 0.06)" }}
        title={<Space wrap>
          <span>{cluster.clusterName}</span>
          <Tag color="blue">{cluster.kubeVersion}</Tag>
          <Badge status="success" text="运行中" />
        </Space>}
        extra={<Button type="primary" size="large" onClick={onEnter}>进入集群 →</Button>}
      >
        <Descriptions size="small" column={{ xs: 1, md: 2, lg: 2, xl: 2, xxl: 2 }} items={[
          { key: "uid", label: "集群 UID", children: <Typography.Text copyable className="mono">{cluster.clusterUID}</Typography.Text> },
          { key: "nodes", label: "集群节点", children: <Badge status={readyCount === cluster.nodes.length ? "success" : "warning"} text={`${readyCount} / ${cluster.nodes.length} Ready`} /> },
          { key: "ceph", label: "Ceph 存储", children: ceph.enabled ? <Space wrap><Tag color={ceph.phase === "Ready" ? "success" : "warning"}>{ceph.phase || "未知"}</Tag><span className="mono">{ceph.fsid}</span></Space> : "未启用" },
          { key: "gpu", label: "加速卡", children: gpuSummary(cluster.nodes) },
        ]} />
        <div style={{ marginTop: 16, paddingTop: 14, borderTop: "1px solid #f0f0f0" }}>
          <Typography.Text type="secondary">点击「进入集群」查看节点详情或执行节点与存储扩容。</Typography.Text>
        </div>
      </Card>
    </main>
  );
}

function ClusterDetailPage({ cluster, yaml, refreshing, onRefresh, onScale, onDeleteRun, onBack }) {
  const { message } = App.useApp();
  const [preview, setPreview] = useState(null);
  const [checking, setChecking] = useState(false);
  async function previewDelete(node) {
    if (!cluster.hasBaseline) {
      message.warning(errorMessage({ code: "delete_baseline" }));
      return;
    }
    if (checking) return;
    setChecking(true);
    try {
      const data = await api.validateDeleteNode({ clusterUID: cluster.clusterUID, node: node.name, skipNodeCleanup: false });
      setPreview(data);
    } catch (error) {
      message.error(errorMessage(error));
    } finally {
      setChecking(false);
    }
  }
  const ceph = cluster.ceph;
  const configuredLinks = aniLinks(yaml).filter(([, value]) => value && value !== "[REDACTED]");
  return (
    <main className="installer-shell">
      <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 12, marginBottom: 22 }}>
        <Space wrap size="middle">
          <Typography.Title level={2} style={{ margin: 0 }}>{cluster.clusterName}</Typography.Title>
          <Tag color="blue">{cluster.kubeVersion}</Tag>
          <Badge status="success" text="已就绪" />
        </Space>
        <Button onClick={onBack}>返回</Button>
      </div>
      <Card className="section" title="集群信息">
        <Descriptions size="small" column={{ xs: 1, md: 2, lg: 2, xl: 2, xxl: 2 }} items={[
          { key: "uid", label: "集群 UID", children: <Typography.Text copyable className="mono">{cluster.clusterUID}</Typography.Text> },
          { key: "ceph", label: "Ceph 存储", children: ceph.enabled ? <Space wrap><Tag color={ceph.phase === "Ready" ? "success" : "warning"}>{ceph.phase || "未知"}</Tag><span className="mono">{ceph.fsid}</span></Space> : "未启用" },
          ...configuredLinks.map(([label, value]) => ({ key: label, label, children: renderLink(value) })),
        ]} />
      </Card>
      {cluster.lastDeleteRunID && <Alert className="section" type="warning" showIcon
        message={cluster.activeDeleteRunID ? "正在删除节点" : "有未完成的删除任务"}
        action={<Button onClick={() => onDeleteRun(cluster.lastDeleteRunID)}>继续删除</Button>} />}
      <Card
        className="section"
        title={`集群节点（${cluster.nodes.length}）`}
        extra={<Space wrap>
          <Button loading={refreshing} onClick={onRefresh}>刷新</Button>
          <Button type="primary" disabled={!!cluster.activeDeleteRunID || cluster.deleteLocked} onClick={onScale}>{cluster.lastRunID ? "继续扩容" : "扩容节点"}</Button>
        </Space>}
      >
        <Spin spinning={checking} tip="正在核对节点与业务 Pod">
          <ClusterNodesTable cluster={cluster} onDelete={previewDelete} />
        </Spin>
      </Card>
      {preview && <DeleteNodeConfirm clusterUID={cluster.clusterUID} preview={preview}
        onCancel={() => setPreview(null)} onStart={onDeleteRun} />}
    </main>
  );
}

function Installer() {
  const { message } = App.useApp();
  const [bootstrap, setBootstrap] = useState(null);
  const [draft, setDraft] = useState(null);
  const [loadError, setLoadError] = useState(null);
  const [editing, setEditing] = useState(false);
  const [configGroup, setConfigGroup] = useState("metadata");
  const [showProgress, setShowProgress] = useState(false);
  const [runID, setRunID] = useState("");
  const [cluster, setCluster] = useState(null);
  const [readyChecked, setReadyChecked] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [view, setView] = useState(initialView);
  const [deleteID, setDeleteID] = useState("");
  const { run, refresh, watchLog, error: runError, disconnected } = useRun(runID);

  useEffect(() => {
    let mounted = true;
    Promise.all([
      api.bootstrap(),
      api.getConfig(),
      api.clusterStatus().catch(() => ({ ready: false })),
    ]).then(([options, saved, status]) => {
      if (!mounted) return;
      const { templateRegistry, ...config } = saved;
      setBootstrap({ ...options, templateRegistry });
      setDraft(config);
      setCluster(status);
      if (status?.ready && status.activeDeleteRunID) {
        setDeleteID(status.activeDeleteRunID);
        setView("delete-node");
      } else if (status?.ready && status.activeRunID) setView("scale-out");
      else if (initialView() === "delete-node") {
        if (status?.lastDeleteRunID) setDeleteID(status.lastDeleteRunID);
        else setView("cluster");
      }
      const id = /^\/runs\/([^/]+)\/?$/.exec(window.location.pathname)?.[1] || options.runID;
      if (id) {
        openRun(id);
        setRunID(id);
      }
      setReadyChecked(true);
    }).catch((error) => {
      if (mounted) setLoadError(errorMessage(error));
    });
    return () => { mounted = false; };
  }, []);

  async function refreshCluster() {
    setRefreshing(true);
    try {
      const [status, saved] = await Promise.all([api.clusterStatus(), api.getConfig().catch(() => null)]);
      setCluster(status);
      if (saved) {
        const { templateRegistry: _templateRegistry, ...config } = saved;
        setDraft(config);
      }
      if (!status?.ready) setView("install");
    } catch (error) {
      message.error(errorMessage(error));
    } finally {
      setRefreshing(false);
    }
  }

  async function start() {
    setView("install");
    try {
      const result = editing ? await api.resume(runID) : await api.startRun();
      setEditing(false);
      refresh();
      openRun(result.id);
      setRunID(result.id);
    } catch (error) {
      if (error.code === "run_exists") {
        const options = await api.bootstrap().catch(() => null);
        if (options?.runID) {
          openRun(options.runID);
          setRunID(options.runID);
          return;
        }
      }
      message.error(errorMessage(error));
    }
  }

  const complete = run?.state?.status === "Succeeded";
  const waitingRun = Boolean(runID && !run && !runError);
  const installActive = Boolean(runID && !complete);
  const current = !runID || editing ? 0 : complete && !showProgress ? 2 : 1;

  useEffect(() => {
    if (!complete) return;
    let mounted = true;
    api.clusterStatus().catch(() => ({ ready: false })).then((status) => {
      if (mounted) setCluster(status);
    });
    return () => { mounted = false; };
  }, [complete]);

  useEffect(() => {
    if (!readyChecked || waitingRun || !cluster?.ready || (installActive && view !== "delete-node")) return;
    const hash = view === "home" ? "" : `#${view}`;
    if (window.location.hash !== hash) {
      window.history.replaceState(null, "", window.location.pathname + window.location.search + hash);
    }
  }, [readyChecked, waitingRun, cluster?.ready, installActive, view]);

  if (loadError) {
    return (
      <main className="installer-shell">
        <Typography.Title level={2} className="installer-title">ANI 集群安装</Typography.Title>
        <Alert type="error" showIcon message={loadError} />
      </main>
    );
  }

  if (!readyChecked || waitingRun) {
    return (
      <main className="installer-shell">
        <div className="loading"><Spin /></div>
      </main>
    );
  }

  if (cluster?.ready && view === "delete-node" && deleteID) {
    return <DeleteNodePage id={deleteID} onBack={() => { setView("cluster"); refreshCluster(); }} />;
  }
  if (cluster?.ready && !installActive && view !== "install") {
    if (view === "scale-out") {
      return (
        <ScaleOutPage
          initial={cluster}
          workDir={bootstrap?.installDir}
          onChange={setCluster}
          onBack={() => { setView("cluster"); refreshCluster(); }}
        />
      );
    }
    if (view === "cluster") {
      return (
        <ClusterDetailPage
          cluster={cluster}
          key={cluster.clusterUID}
          onDeleteRun={(id) => { setDeleteID(id); setView("delete-node"); }}
          yaml={draft?.yaml}
          refreshing={refreshing}
          onRefresh={refreshCluster}
          onScale={() => setView("scale-out")}
          onBack={() => setView("home")}
        />
      );
    }
    return (
      <ClusterHomePage
        cluster={cluster}
        hasRun={Boolean(runID)}
        onEnter={() => setView("cluster")}
        onInstall={() => setView("install")}
      />
    );
  }

  const canManageCluster = Boolean(cluster?.ready && !installActive);
  return (
    <main className="installer-shell">
      <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 12, marginBottom: 22, flexShrink: 0 }}>
        <Typography.Title level={2} style={{ margin: 0 }}>ANI 集群安装</Typography.Title>
        {canManageCluster && <Button onClick={() => setView("home")}>返回集群管理</Button>}
      </div>
      <div className="steps-scroll">
        <Steps responsive={false} current={current} size="small" items={titles.map((title) => ({ title }))} />
      </div>
      {!draft ? (
        <div className="loading"><Spin /></div>
      ) : current === 0 ? (
        <ConfigPage
          draft={draft}
          setDraft={setDraft}
          workDir={bootstrap.installDir}
          defaults={bootstrap.defaults}
          templateRegistry={bootstrap.templateRegistry}
          group={configGroup}
          setGroup={setConfigGroup}
          onStart={start}
        />
      ) : current === 1 ? (
        <ProgressPage {...{ runID, run, refresh, watchLog, disconnected }} error={runError}
          onEdit={() => { setConfigGroup("review"); setEditing(true); }}
          onViewResult={complete ? () => setShowProgress(false) : undefined} />
      ) : (
        <ResultPage
          yaml={draft.yaml}
          onViewRun={() => setShowProgress(true)}
          onCluster={canManageCluster ? () => setView("cluster") : undefined}
          onScale={canManageCluster ? () => setView("scale-out") : undefined}
        />
      )}
    </main>
  );
}

createRoot(document.getElementById("root")).render(
  <ConfigProvider locale={zhCN} theme={{ token: { colorPrimary: "#245de0", borderRadius: 6 } }}>
    <App><Installer /></App>
  </ConfigProvider>,
);
