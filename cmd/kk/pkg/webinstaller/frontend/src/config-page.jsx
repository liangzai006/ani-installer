import React, { useEffect, useMemo, useRef, useState } from "react";
import {
  Alert,
  Button,
  Card,
  Form,
  Input,
  Menu,
  Space,
  Table,
  Tag,
  Typography,
  Upload,
  App,
} from "antd";
import { DeleteOutlined, FolderOpenOutlined, PlusOutlined } from "@ant-design/icons";
import { parseDocument } from "yaml";

import {
  ANIConfiguration,
  ClusterInformation,
  ControlPlaneConfiguration,
  DNSConfiguration,
  EtcdConfiguration,
  KubernetesConfiguration,
  NetworkConfiguration,
  RegistryConfiguration,
  StorageConfiguration,
  SystemConfiguration,
  aniAccessEndpoints,
  configGroups,
  registryAuthDefaults,
} from "./config-groups.jsx";
import { NodeEditor, nodeConfig, roleNodeNames, roles } from "./nodes.jsx";
import { BatchNodeEditor } from "./nodes-batch.jsx";
import { ArtifactPicker } from "./artifact-picker.jsx";
import { NativeConfigEditor } from "./config-editor.jsx";
import { Field, Section } from "./config-fields.jsx";

import { api, errorMessage, fieldMessage } from "./api.js";

function get(source, path, fallback) {
  let node = source;
  for (const key of path) {
    if (node === null || node === undefined) return fallback;
    node = node[key];
  }
  return node === undefined || node === null ? fallback : node;
}

// The wizard keeps the native YAML as the single source of truth; the form
// writes into the same document so hand edits and form edits cannot diverge.
export function ConfigPage({ draft, setDraft, workDir, defaults, templateRegistry, group, setGroup, onStart }) {
  const { message } = App.useApp();
  const reviewing = group === "review";
  const groupIndex = configGroups.findIndex(({ key }) => key === group);
  const [picker, setPicker] = useState(false);
  const [node, setNode] = useState(null);
  const [batch, setBatch] = useState(false);
  const [fields, setFields] = useState([]);
  const [busy, setBusy] = useState(false);

  const parsed = useMemo(() => {
    try {
      const doc = parseDocument(draft.yaml);
      if (doc.errors?.length) return { error: doc.errors[0].message };
      return { doc, config: doc.toJS() || {} };
    } catch (e) {
      return { error: e.message };
    }
  }, [draft.yaml]);

  const config = parsed.config || {};
  const configuredHosts = get(config, ["spec", "hosts"], []);
  const hosts = Array.isArray(configuredHosts) ? configuredHosts : [];
  const roleGroups = get(config, ["spec", "roleGroups"], {});
  const roleMembers = (role) => roleNodeNames([
    ...(roleGroups[role] || []),
    ...(role === "control-plane" ? roleGroups.master || [] : []),
  ]);

  const write = (mutate) => {
    if (!parsed.doc) {
      message.error("请先修正 YAML 语法");
      return;
    }
    const doc = parseDocument(draft.yaml);
    mutate(doc);
    setDraft({ ...draft, yaml: doc.toString({ lineWidth: 0 }) });
    setFields([]);
  };

  const val = (path, fallback = "") => get(config, path.split("."), fallback);
  const set = (path, value) =>
    write((doc) => doc.setIn(Array.isArray(path) ? path : path.split("."), value));
  const remove = (path) =>
    write((doc) => doc.deleteIn(Array.isArray(path) ? path : path.split(".")));
  const patch = (changes) =>
    write((doc) =>
      changes.forEach(([path, value]) =>
        doc.setIn(Array.isArray(path) ? path : path.split("."), value),
      ),
    );

  const rawHost = String(val("spec.controlPlaneEndpoint.address") || hosts[0]?.address || hosts[0]?.internalAddress || "").trim();
  const accessHost = rawHost.includes(":") && !rawHost.startsWith("[") ? `[${rawHost}]` : rawHost;
  const previousAccessHost = useRef("");
  useEffect(() => {
    if (reviewing || !parsed.doc) return;
    const previous = previousAccessHost.current;
    previousAccessHost.current = accessHost;
    if (!accessHost && !previous) return;
    const changes = [];
    for (const { path, scheme, port, suffix = "" } of aniAccessEndpoints) {
      const current = val(path);
      const oldURL = previous && `${scheme}://${previous}:${port}${suffix}`;
      const nextURL = accessHost && `${scheme}://${accessHost}:${port}${suffix}`;
      if ((!current || current === oldURL) && current !== nextURL) changes.push([path, nextURL]);
    }
    if (changes.length) patch(changes);
  }, [accessHost, reviewing]);

  const groupProps = { val, set, remove, patch, hosts, defaults };
  const originalRegistry = useRef(templateRegistry);
  function setRegistryAddress(address, previous) {
    if (address === val("spec.registry.privateRegistry")) return;
    write((doc) => {
      const oldPath = ["spec", "registry", "auths", previous];
      const dest = ["spec", "registry", "auths", address];
      doc.setIn(["spec", "registry", "privateRegistry"], address);
      if (!address || !previous || !doc.hasIn(oldPath) || doc.hasIn(dest)) return;
      const auth = doc.getIn(oldPath);
      if (auth.get("password") === "[REDACTED]") {
        if (previous === originalRegistry.current && auth.get("username") === registryAuthDefaults.username) {
          auth.set("password", registryAuthDefaults.password);
        } else {
          auth.set("password", "");
          message.info("请填写新仓库地址对应的密码");
        }
      }
      doc.deleteIn(oldPath);
      doc.setIn(dest, auth);
    });
  }

  function updateCephNode(doc, name, newName) {
    const path = ["spec", "storage", "ceph", "nodes"];
    const entries = doc.getIn(path)?.toJSON?.() || [];
    const index = entries.findIndex((entry) => entry.name === name);
    if (index < 0) return;
    if (newName) doc.setIn([...path, index, "name"], newName);
    else doc.deleteIn([...path, index]);
  }

  function saveNode(values) {
    const editing = hosts.find((host) => host.name === node?.name);
    const entry = nodeConfig({ ...editing, ...values });
    const chosen = values.roles || [];
    write((doc) => {
      const list = editing ? hosts.map((host) => host.name === editing.name ? entry : host) : [...hosts, entry];
      doc.setIn(["spec", "hosts"], list);
      if (editing && editing.name !== entry.name) updateCephNode(doc, editing.name, entry.name);
      const groups = { ...roleGroups };
      for (const [role, members] of Object.entries(roleGroups)) {
        const names = roleNodeNames(members);
        if (!editing || !names.includes(editing.name)) continue;
        const canonical = role === "master" ? "control-plane" : role;
        const managed = roles.some(({ value }) => value === canonical);
        groups[role] = managed && !chosen.includes(canonical)
          ? names.filter((name) => name !== editing.name)
          : names.map((name) => name === editing.name ? entry.name : name);
      }
      for (const role of chosen) {
        if (roleNodeNames(groups[role] || []).includes(entry.name)) continue;
        if (role === "control-plane" && roleNodeNames(groups.master || []).includes(entry.name)) continue;
        const key = role === "control-plane" && groups.master && !groups[role] ? "master" : role;
        groups[key] = [...(groups[key] || []), entry.name];
      }
      doc.setIn(["spec", "roleGroups"], groups);
    });
    setNode(null);
  }

  function saveBatch({ nodes, roleGroups: groups }) {
    write((doc) => {
      const list = (doc.getIn(["spec", "hosts"])?.toJSON?.() || []).slice();
      list.push(...nodes.map(nodeConfig));
      doc.setIn(["spec", "hosts"], list);
      for (const [role, members] of Object.entries(groups)) {
        const existing = roleGroups[role] || [];
        doc.setIn(["spec", "roleGroups", role], [...existing, ...members]);
      }
    });
    setBatch(false);
  }

  function removeNode(name) {
    write((doc) => {
      const list = (doc.getIn(["spec", "hosts"])?.toJSON?.() || []).filter(
        (host) => host.name !== name,
      );
      doc.setIn(["spec", "hosts"], list);
      updateCephNode(doc, name);
      Object.entries(roleGroups).forEach(([role, members]) => {
        doc.setIn(["spec", "roleGroups", role], roleNodeNames(members).filter((item) => item !== name));
      });
    });
  }

  async function next() {
    setBusy(true);
    setFields([]);
    try {
      await api.validate(draft);
      await api.putConfig(draft);
      await onStart();
    } catch (e) {
      setFields(e.fields || []);
      if (!e.fields?.length) message.error(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }

  const fieldAlert = fields.length ? (
    <Alert
      type="error"
      showIcon
      className="space-bottom"
      message="配置校验未通过"
      description={
        <ul className="field-errors">
          {fields.map((field) => (
            <li key={field.path}>
              <code>{field.path}</code> — {fieldMessage(field)}
            </li>
          ))}
        </ul>
      }
    />
  ) : null;

  const importYAML = (
    <Upload accept=".yaml,.yml" showUploadList={false} beforeUpload={async (file) => {
      try {
        const yaml = await file.text();
        const doc = parseDocument(yaml);
        if (doc.errors.length || doc.get("kind") !== "Cluster" ||
            doc.get("apiVersion") !== "kubekey.kubesphere.io/v1alpha2" || !doc.getIn(["metadata", "name"])) {
          throw new Error("请选择有效的 KubeKey v1alpha2 Cluster YAML");
        }
        originalRegistry.current = null;
        setDraft({ ...draft, yaml });
        setFields([]);
        message.success("已导入 Cluster YAML");
      } catch (err) {
        message.error(err.message);
      }
      return Upload.LIST_IGNORE;
    }}>
      <Button>导入 YAML</Button>
    </Upload>
  );

  function exportYAML() {
    const url = URL.createObjectURL(new Blob([draft.yaml], { type: "text/yaml;charset=utf-8" }));
    const link = document.createElement("a");
    link.href = url;
    link.download = "cluster.yaml";
    link.click();
    URL.revokeObjectURL(url);
  }

  const nodesPane = (
    <Section
      title="节点与角色（hosts / roleGroups）"
      extra={
        <Space>
          <Button aria-label="批量添加节点" icon={<PlusOutlined />} onClick={() => setBatch(true)}>
            批量添加
          </Button>
          <Button type="primary" icon={<PlusOutlined />} onClick={() => setNode({})}>
            添加节点
          </Button>
        </Space>
      }
    >
      <Table
        size="small"
        rowKey="name"
        dataSource={hosts}
        pagination={false}
        locale={{ emptyText: "尚未添加节点" }}
        columns={[
          { title: "名称", dataIndex: "name" },
          { title: "地址", dataIndex: "address" },
          { title: "内网地址", dataIndex: "internalAddress" },
          { title: "用户", dataIndex: "user" },
          {
            title: "角色",
            render: (_, host) => (
              <Space size={[0, 4]} wrap>
                {roles
                  .filter(({ value }) => roleMembers(value).includes(host.name))
                  .map(({ value, label }) => (
                    <Tag key={value}>{label}</Tag>
                  ))}
              </Space>
            ),
          },
          {
            title: "操作",
            width: 150,
            render: (_, host) => (
              <Space>
                <Button
                  size="small"
                  onClick={() =>
                    setNode({
                      ...host,
                      roles: roles
                        .filter(({ value }) => roleMembers(value).includes(host.name))
                        .map(({ value }) => value),
                      auth: host.privateKeyPath ? "key" : host.privateKey ? "inline" : "password",
                    })
                  }
                >
                  编辑
                </Button>
                <Button size="small" onClick={() => setNode({ copyFrom: {
                  ...host,
                  password: host.password === "[REDACTED]" ? "" : host.password,
                  privateKey: host.privateKey === "[REDACTED]" ? "" : host.privateKey,
                  auth: host.privateKeyPath ? "key" : host.privateKey && host.privateKey !== "[REDACTED]" ? "inline" : "password",
                  roles: roles.filter(({ value }) => roleMembers(value).includes(host.name)).map(({ value }) => value),
                } })}>复制</Button>
                <Button
                  size="small"
                  danger
                  aria-label="删除节点"
                  icon={<DeleteOutlined />}
                  onClick={() => removeNode(host.name)}
                />
              </Space>
            ),
          },
        ]}
      />
    </Section>
  );

  const installPane = (
    <Section title="安装选项（Install Options）">
      <Field label="离线包" configKey="artifact" help="必须是安装机本地可读的离线包文件">
        <Space.Compact block>
          <Input
            aria-label="离线包"
            value={draft.artifact}
            placeholder={`例如 ${workDir}/ani-artifact.tar.gz`}
            onChange={(e) => setDraft({ ...draft, artifact: e.target.value })}
          />
          <Button aria-label="浏览离线包" icon={<FolderOpenOutlined />} onClick={() => setPicker(true)}>
            浏览
          </Button>
        </Space.Compact>
      </Field>
    </Section>
  );

  const panes = {
    metadata: () => <ClusterInformation {...groupProps} extra={importYAML} />,
    hosts: () => nodesPane,
    controlPlaneEndpoint: () => <ControlPlaneConfiguration {...groupProps} />,
    kubernetes: () => <KubernetesConfiguration {...groupProps} />,
    system: () => <SystemConfiguration {...groupProps} />,
    etcd: () => <EtcdConfiguration {...groupProps} />,
    network: () => <NetworkConfiguration {...groupProps} />,
    storage: () => <StorageConfiguration {...groupProps} />,
    dns: () => <DNSConfiguration {...groupProps} />,
    registry: () => <RegistryConfiguration {...groupProps} setRegistryAddress={setRegistryAddress} />,
    ani: () => <ANIConfiguration {...groupProps} />,
    installation: () => installPane,
    review: () => (
      <>
        {fieldAlert}
        <Section title="最终 YAML（Cluster）" extra={
          <Space>{importYAML}<Button onClick={exportYAML}>导出 YAML</Button></Space>
        }>
          <Typography.Paragraph type="secondary">
            凭据字段显示为 <code>[REDACTED]</code>，保存时会沿用已存值；要更换请直接填入新值。
          </Typography.Paragraph>
          <NativeConfigEditor
            value={draft.yaml}
            error={parsed.error}
            onChange={(yaml) => {
              setDraft({ ...draft, yaml });
              setFields([]);
            }}
          />
        </Section>
      </>
    ),
  };

  return (
    <>
      <div className="config-layout">
        <Card size="small" className="config-nav">
          <Menu
            mode="inline"
            disabled={busy}
            selectedKeys={[group]}
            onSelect={({ key }) => setGroup(key)}
            items={configGroups.map(({ key, label, english }) => ({
              key,
              label: (
                <span>
                  {label}
                  <span className="menu-english">{english}</span>
                </span>
              ),
            }))}
          />
        </Card>
        <div className="config-body">
          <Form layout="vertical" component={false}>{(panes[group] || panes.metadata)()}</Form>
          <div className="wizard-actions">
            {reviewing ? (
              <>
                <Button size="large" disabled={busy} onClick={() => setGroup("installation")}>上一步</Button>
                <Button type="primary" size="large" loading={busy} onClick={next}>开始安装</Button>
              </>
            ) : (
              <Button type="primary" size="large" onClick={() => setGroup(configGroups[groupIndex + 1].key)}>
                下一步
              </Button>
            )}
          </div>
        </div>
      </div>
      <ArtifactPicker
        open={picker}
        initialDirectory={draft.artifact ? draft.artifact.replace(/\/[^/]*$/, "") : workDir}
        browse={async (directory) => api.files(directory)}
        onCancel={() => setPicker(false)}
        onSelect={(path) => {
          setDraft({ ...draft, artifact: path });
          setPicker(false);
        }}
      />
      {node && (
        <NodeEditor
          open
          node={node.name ? node : undefined}
          copyFrom={node.copyFrom}
          names={hosts.map((host) => host.name)}
          onCancel={() => setNode(null)}
          onSave={saveNode}
        />
      )}
      <BatchNodeEditor
        open={batch}
        hosts={hosts.map((host) => ({
          ...host,
          password: host.password === "[REDACTED]" ? "" : host.password,
          privateKey: host.privateKey === "[REDACTED]" ? "" : host.privateKey,
        }))}
        namePrefix="node"
        parseAddresses={async (addresses) => {
          try {
            return await api.parseAddresses(addresses);
          } catch (error) {
            throw new Error(errorMessage(error));
          }
        }}
        onCancel={() => setBatch(false)}
        onSave={saveBatch}
      />
    </>
  );
}

export { roleNodeNames };
