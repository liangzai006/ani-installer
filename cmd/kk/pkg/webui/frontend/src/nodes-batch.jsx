import React, { useEffect, useState } from "react";
import { Alert, Button, Checkbox, Form, Input, Modal, Select, Table } from "antd";
import { NodeAuthenticationFields, roleNodeNames, roles } from "./nodes.jsx";

function parseNodes({ addresses: _addresses, namePrefix, roles: chosen, roleRanges, ...common }, hosts, addresses) {
  const names = new Set(hosts.map((host) => host.name));
  const seen = new Set(hosts.map((host) => host.address));
  const nodes = [];
  let index = 1;
  addresses.forEach((address) => {
    if (seen.has(address))
      throw new Error(`节点地址重复：${address}`);
    let name;
    do {
      name = `${namePrefix.trim()}-${index++}`;
    } while (names.has(name));
    names.add(name);
    seen.add(address);
    nodes.push({ ...common, name, address, roles: [] });
  });
  const roleGroups = {};
  const nodeNames = new Set(nodes.map((node) => node.name));
  for (const role of chosen) {
    const input = (roleRanges?.[role] || "").trim();
    const entries = input ? input.split(/[\s,，]+/).map((entry) => {
      const name = entry.startsWith("[") ? `${namePrefix.trim()}-${entry}` : entry;
      return name.replace(/(\[\d+:)\]$/, (_, start) => `${start}${index - 1}]`);
    }) : [...nodeNames];
    const selected = roleNodeNames(entries);
    if (!selected.length || selected.some((name) => !nodeNames.has(name)))
      throw new Error(`${role} 的节点范围不在本次节点列表中，请核对节点名称和编号`);
    roleGroups[role] = entries;
    for (const node of nodes) {
      if (selected.includes(node.name)) node.roles.push(role);
    }
  }
  return { nodes, roleGroups };
}

export function BatchNodeEditor({ open, hosts, namePrefix, parseAddresses, onCancel, onSave }) {
  const [form] = Form.useForm();
  const [preview, setPreview] = useState(null);
  const [parsing, setParsing] = useState(false);
  const [error, setError] = useState("");
  const chosenRoles = Form.useWatch("roles", form) || [];
  const prefix = Form.useWatch("namePrefix", form) || namePrefix;
  const nodes = preview?.nodes || [];
  useEffect(() => {
    if (!open) return;
    const first = hosts[0] || {};
    form.resetFields();
    form.setFieldsValue({
      namePrefix,
      addresses: "",
      roles: ["worker"],
      roleRanges: {},
      gpu: "",
      user: first.user || "ubuntu",
      port: first.port || 22,
      password: first.password || "",
      privateKeyPath: first.privateKeyPath,
      privateKey: first.privateKey,
      auth: first.privateKeyPath ? "key" : first.privateKey ? "inline" : "password",
    });
    setPreview(null);
    setError("");
  }, [open, hosts, namePrefix]);

  async function parse() {
    setParsing(true);
    try {
      const values = await form.validateFields();
      const { addresses } = await parseAddresses(values.addresses);
      setPreview(parseNodes(values, hosts, addresses));
      setError("");
    } catch (e) {
      setPreview(null);
      if (e instanceof Error) setError(e.message);
    } finally {
      setParsing(false);
    }
  }

  return (
    <Modal
      title="批量添加节点（Batch Add Nodes）"
      open={open}
      width={960}
      styles={{ body: { maxHeight: "calc(100vh - 260px)", overflowY: "auto" } }}
      onCancel={onCancel}
      destroyOnClose
      footer={[
        <Button key="cancel" onClick={onCancel}>取消</Button>,
        <Button key="parse" onClick={parse} loading={parsing}>解析预览</Button>,
        <Button
          key="add"
          type="primary"
          disabled={!nodes.length}
          onClick={() => onSave(preview)}
        >
          {nodes.length ? `添加 ${nodes.length} 个节点` : "添加节点"}
        </Button>,
      ]}
    >
      <Form
        form={form}
        layout="vertical"
        className="node-form"
        requiredMark={false}
        disabled={parsing}
        onValuesChange={() => {
          setPreview(null);
          setError("");
        }}
      >
        <div className="two-cols">
          <Form.Item
            name="namePrefix"
            label="节点名前缀（name）"
            rules={[{ required: true, whitespace: true, message: "请输入节点名前缀" }]}
          >
            <Input />
          </Form.Item>
          <Form.Item name="gpu" label="GPU 类型（gpu）">
            <Select
              options={[{ value: "", label: "无 GPU" }, { value: "nvidia", label: "NVIDIA" }]}
            />
          </Form.Item>
        </div>
        <Form.Item
          name="addresses"
          label="节点地址（address）"
          extra="支持 192.168.102.100-120、完整起止 IP、单个 IP 或主机名；多个范围用换行、空格或逗号分隔。内网地址默认使用该地址。"
          rules={[{ required: true, whitespace: true, message: "请输入节点地址" }]}
        >
          <Input.TextArea
            aria-label="批量节点地址"
            className="mono"
            autoSize={{ minRows: 3, maxRows: 5 }}
            spellCheck={false}
          />
        </Form.Item>
        <Form.Item
          name="roles"
          label="节点角色（roleGroups）"
          extra="范围留空使用本次全部节点；[3:] 表示从编号 3 到本次最后一个节点。范围包含两端，多个名称或范围用空格、逗号分隔。"
          rules={[{ required: true, message: "至少选择一个角色" }]}
        >
          <Checkbox.Group options={roles} />
        </Form.Item>
        <div className="two-cols">
          {chosenRoles.map((role) => (
            <Form.Item
              key={role}
              name={["roleRanges", role]}
              label={`${roles.find((item) => item.value === role)?.label} 节点范围`}
            >
              <Input placeholder={`留空使用本次全部节点，或 ${prefix}-[1:3]`} />
            </Form.Item>
          ))}
        </div>
        <NodeAuthenticationFields form={form} />
      </Form>
      {error && <Alert type="error" showIcon message={error} />}
      {nodes.length > 0 && (
        <Table
          size="small"
          rowKey="name"
          dataSource={nodes}
          pagination={false}
          scroll={{ y: 200 }}
          columns={[
            { title: "节点（name）", dataIndex: "name" },
            { title: "地址（address）", dataIndex: "address" },
            { title: "用户（user）", dataIndex: "user" },
            { title: "端口（port）", dataIndex: "port", width: 90 },
            {
              title: "角色（roleGroups）",
              render: (_, node) => node.roles
                .map((role) => roles.find((item) => item.value === role)?.label)
                .join(" / "),
            },
          ]}
        />
      )}
    </Modal>
  );
}
