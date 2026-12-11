import React from "react";
import {
  Alert,
  Button,
  Card,
  Descriptions,
  Empty,
  Space,
  Table,
  Tag,
  Typography,
  Upload,
} from "antd";
import {
  ApartmentOutlined,
  ArrowRightOutlined,
  PlusOutlined,
  UploadOutlined,
} from "@ant-design/icons";
import "./clusters.css";

const { Text } = Typography;
const gigabytes = (bytes) => (bytes / 1024 ** 3).toFixed(1) + " GiB";

export function ClusterHome({ cluster, onCreate, onManage }) {
  if (!cluster?.exists)
    return (
      <Card className="cluster-empty">
        {cluster?.error && (
          <Alert
            type="error"
            showIcon
            message="集群信息读取失败"
            description={cluster.error}
          />
        )}
        <Empty
          image={<ApartmentOutlined className="cluster-empty-icon" />}
          description={
            <>
              <h3>
                {cluster?.error ? "暂时无法读取集群信息" : "尚未发现集群"}
              </h3>
              <p>
                在当前安装机创建 ANI 集群，或使用已有集群的 kubeconfig 启动。
              </p>
            </>
          }
        >
          <Button type="primary" icon={<PlusOutlined />} onClick={onCreate}>
            新建集群
          </Button>
        </Empty>
      </Card>
    );
  return (
    <>
      {cluster.error && (
        <Alert
          type="warning"
          showIcon
          message="已发现集群，当前连接失败"
          description={cluster.error}
          className="space-bottom"
        />
      )}
      <Card className="cluster-entry">
        <div className="cluster-entry-heading">
          <div className="summary-cluster">
            <div className="cluster-icon">
              <ApartmentOutlined />
            </div>
            <div>
              <strong>{cluster.name || cluster.context || "当前集群"}</strong>
              <span>{cluster.endpoint}</span>
            </div>
          </div>
          <Tag color={cluster.state === "connected" ? "success" : "warning"}>
            {cluster.state === "connected" ? "已连接" : "连接失败"}
          </Tag>
        </div>
        <div className="cluster-entry-info">
          <div>
            <span>Kubernetes</span>
            <b>{cluster.version || "—"}</b>
          </div>
          <div>
            <span>节点</span>
            <b>
              {cluster.state === "connected"
                ? cluster.nodes.length + " 台"
                : "—"}
            </b>
          </div>
          <div>
            <span>Ready</span>
            <b>
              {cluster.state === "connected"
                ? cluster.nodes.filter((n) => n.ready).length + " 台"
                : "—"}
            </b>
          </div>
          <div>
            <span>Context</span>
            <b>{cluster.context}</b>
          </div>
        </div>
        <div className="cluster-entry-footer">
          <Text type="secondary">来源：{cluster.kubeconfig}</Text>
          <Button type="primary" onClick={onManage}>
            进入管理 <ArrowRightOutlined />
          </Button>
        </div>
      </Card>
    </>
  );
}

export function ClusterManagement({
  cluster,
  onConfigure,
  onImport,
  onProgress,
}) {
  const nodes = cluster.nodes || [];
  const cores = nodes.reduce(
    (sum, n) =>
      sum +
      (n.cpu.endsWith("m") ? parseFloat(n.cpu) / 1000 : parseFloat(n.cpu) || 0),
    0,
  );
  const memory = nodes.reduce((sum, n) => sum + n.memoryBytes, 0);
  return (
    <>
      {cluster.error && (
        <Alert
          type="warning"
          showIcon
          message="无法读取最新节点状态"
          description={cluster.error}
          className="space-bottom"
        />
      )}
      <div className="cluster-stats">
        {[
          ["Kubernetes", cluster.version || "—"],
          [
            "节点 / Ready",
            cluster.state === "connected"
              ? nodes.length + " / " + nodes.filter((n) => n.ready).length
              : "—",
          ],
          ["CPU 容量", cluster.state === "connected" ? cores + " 核" : "—"],
          ["内存容量", cluster.state === "connected" ? gigabytes(memory) : "—"],
        ].map(([label, value]) => (
          <Card key={label}>
            <span>{label}</span>
            <strong>{value}</strong>
          </Card>
        ))}
      </div>
      <Card
        className="section"
        title={cluster.name || cluster.context}
        extra={
          <Tag color={cluster.state === "connected" ? "success" : "warning"}>
            {cluster.state === "connected" ? "已连接" : "连接失败"}
          </Tag>
        }
      >
        <Descriptions
          column={2}
          size="small"
          items={[
            {
              key: "endpoint",
              label: "API Server",
              children: cluster.endpoint,
            },
            { key: "context", label: "Context", children: cluster.context },
            {
              key: "kubeconfig",
              label: "kubeconfig",
              children: (
                <code className="source-path">{cluster.kubeconfig}</code>
              ),
              span: 2,
            },
            {
              key: "config",
              label: "KK 配置",
              children:
                cluster.configSource || "未找到，请导入原生 Cluster YAML",
              span: 2,
            },
          ]}
        />
        <Space wrap className="space-top">
          <Button
            type="primary"
            icon={<PlusOutlined />}
            disabled={!cluster.configYaml}
            onClick={onConfigure}
          >
            配置与节点扩容
          </Button>
          <Upload
            accept=".yaml,.yml"
            showUploadList={false}
            beforeUpload={onImport}
          >
            <Button icon={<UploadOutlined />}>导入 KK 配置</Button>
          </Upload>
          {onProgress && <Button onClick={onProgress}>查看扩容进度</Button>}
        </Space>
      </Card>
      <Card
        className="section"
        title="集群节点"
        extra={<Text type="secondary">读取 Kubernetes 节点信息</Text>}
      >
        <Table
          pagination={false}
          rowKey="name"
          dataSource={nodes}
          scroll={{ x: 850 }}
          locale={{
            emptyText: cluster.error
              ? "集群连接失败，暂时无法获取节点"
              : "暂无节点",
          }}
          columns={[
            {
              title: "节点",
              dataIndex: "name",
              render: (name, node) => (
                <div className="managed-node">
                  <b>{name}</b>
                  <small>{node.ip}</small>
                </div>
              ),
            },
            {
              title: "状态",
              dataIndex: "ready",
              render: (ready) => (
                <Tag color={ready ? "success" : "warning"}>
                  {ready ? "Ready" : "NotReady"}
                </Tag>
              ),
            },
            {
              title: "角色",
              dataIndex: "roles",
              render: (values) => (
                <Space size={3} wrap>
                  {values.map((role) => (
                    <Tag key={role}>{role}</Tag>
                  ))}
                </Space>
              ),
            },
            { title: "版本", dataIndex: "version" },
            { title: "CPU", dataIndex: "cpu" },
            { title: "内存", dataIndex: "memoryBytes", render: gigabytes },
            {
              title: "系统 / 运行时",
              render: (_, node) => (
                <div className="managed-node">
                  <span>{node.os}</span>
                  <small>{node.runtime}</small>
                </div>
              ),
            },
          ]}
        />
      </Card>
    </>
  );
}
