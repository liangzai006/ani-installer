import React, { useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { Alert, App, Button, ConfigProvider, Descriptions, Result, Spin, Steps, Typography } from "antd";
import zhCN from "antd/locale/zh_CN";
import { parse } from "yaml";
import { api, errorMessage } from "./api.js";
import { ConfigPage } from "./config-page.jsx";
import { ProgressPage, useRun } from "./progress-page.jsx";
import "./style.css";

const titles = ["安装配置", "安装进度", "完成"];

function openRun(id) {
  window.history.replaceState(null, "", `/runs/${encodeURIComponent(id)}`);
}

function ResultPage({ yaml, onViewRun }) {
  const ani = parse(yaml)?.spec?.ani;
  const links = [
    ["Console", ani?.public?.consoleURL],
    ["Boss", ani?.public?.bossURL],
    ["推理入口", ani?.inference?.gateway?.publicBaseURL],
  ];
  return (
    <Result
      status="success"
      title="集群安装完成"
      extra={<Button onClick={onViewRun}>查看安装进度</Button>}
    >
      <Descriptions bordered column={1} items={links.map(([label, value]) => ({
        key: label,
        label,
        children: value && value !== "[REDACTED]" ? (
          /^https?:\/\//i.test(value) ? <Typography.Link href={value}>{value}</Typography.Link> : value
        ) : "未配置",
      }))} />
    </Result>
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
  const { run, refresh, watchLog, error: runError, disconnected } = useRun(runID);

  useEffect(() => {
    let mounted = true;
    Promise.all([api.bootstrap(), api.getConfig()]).then(([options, saved]) => {
      if (!mounted) return;
      const { templateRegistry, ...config } = saved;
      setBootstrap({ ...options, templateRegistry });
      setDraft(config);
      const id = /^\/runs\/([^/]+)\/?$/.exec(window.location.pathname)?.[1] || options.runID;
      if (id) {
        openRun(id);
        setRunID(id);
      }
    }).catch((error) => {
      if (mounted) setLoadError(errorMessage(error));
    });
    return () => { mounted = false; };
  }, []);

  async function start() {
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
  const current = !runID || editing ? 0 : complete && !showProgress ? 2 : 1;

  return (
    <main className="installer-shell">
      <Typography.Title level={2} className="installer-title">ANI 集群安装</Typography.Title>
      <div className="steps-scroll">
        <Steps responsive={false} current={current} size="small" items={titles.map((title) => ({ title }))} />
      </div>
      {loadError ? <Alert type="error" showIcon message={loadError} /> : !draft ? (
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
        <ResultPage yaml={draft.yaml} onViewRun={() => setShowProgress(true)} />
      )}
    </main>
  );
}

createRoot(document.getElementById("root")).render(
  <ConfigProvider locale={zhCN} theme={{ token: { colorPrimary: "#245de0", borderRadius: 6 } }}>
    <App><Installer /></App>
  </ConfigProvider>,
);
