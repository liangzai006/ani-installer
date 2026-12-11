import React from "react";
import { Button, Steps, Tag } from "antd";
import { CodeOutlined, LoadingOutlined } from "@ant-design/icons";

const stateNames = {
  pending: "等待执行",
  running: "执行中",
  succeeded: "已完成",
  failed: "失败",
  stopped: "已停止",
  interrupted: "已中断",
};
const stateColors = {
  running: "processing",
  succeeded: "success",
  failed: "error",
  stopped: "default",
  interrupted: "warning",
};
export const operationNames = {
  install: "集群安装",
  registry: "Registry 初始化",
  images: "离线镜像导入",
  "add-nodes": "节点扩容",
};

export function Status({ value }) {
  return (
    <Tag
      color={stateColors[value]}
      icon={value === "running" ? <LoadingOutlined /> : undefined}
    >
      {stateNames[value] || value}
    </Tag>
  );
}

export function InstallationProgress({ task, onViewLog }) {
  const stages = task.stages || task.steps;
  const completed = stages.filter(
    (stage) => stage.state === "succeeded",
  ).length;
  return (
    <section className="installation-progress" aria-label="安装进度">
      <div className="progress-heading">
        <div>
          <h3>安装进度</h3>
          <span>
            已完成 {completed} / {stages.length} 个阶段
          </span>
        </div>
        <Button icon={<CodeOutlined />} onClick={onViewLog}>
          查看日志
        </Button>
      </div>
      <div className="steps-scroll" tabIndex={0} aria-label="安装阶段">
        <Steps
          className="installation-stages"
          size="small"
          labelPlacement="vertical"
          responsive={false}
          items={stages.map((stage) => ({
            title: stage.title,
            status:
              stage.state === "succeeded"
                ? "finish"
                : stage.state === "running"
                  ? "process"
                  : ["failed", "stopped", "interrupted"].includes(stage.state)
                    ? "error"
                    : "wait",
            description: stateNames[stage.state] || stage.state,
          }))}
        />
      </div>
    </section>
  );
}
