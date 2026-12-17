import React, { useEffect } from "react";
import {
  Checkbox,
  Divider,
  Form,
  Input,
  InputNumber,
  Modal,
  Segmented,
  Select,
} from "antd";
import { AdvancedConfiguration, MapInput } from "./config-fields.jsx";

export const gpuOptions = [
  { value: "", label: "无 GPU" },
  { value: "nvidia", label: "NVIDIA" },
  { value: "hygon", label: "海光 HCU" },
  { value: "denglin", label: "登临" },
];

export const roles = [
  { value: "control-plane", label: "Control Plane" },
  { value: "etcd", label: "Etcd" },
  { value: "worker", label: "Worker" },
  { value: "registry", label: "Registry" },
];

export function roleNodeNames(entries) {
  return entries.flatMap((entry) => {
    const range = entry.match(/^(.*?)\[(\d+):(\d+)\]$/);
    if (!range) return [entry];
    const names = [];
    for (let index = Number(range[2]); index <= Number(range[3]); index++)
      names.push(`${range[1]}${index}`);
    return names;
  });
}

export function NodeEditor({ node, copyFrom, open, names, title, onCancel, onSave }) {
  const [form] = Form.useForm();
  useEffect(() => {
    if (open) {
      form.resetFields();
      form.setFieldsValue(
        node || copyFrom || {
          name: "",
          address: "",
          internalAddress: "",
          user: "ubuntu",
          port: 22,
          auth: "password",
          roles: ["worker"],
          gpu: "",
        },
      );
    }
  }, [open, node, copyFrom]);
  return (
    <Modal
      title={title || (node ? "编辑节点（Edit Node）" : copyFrom ? "复制节点（Copy Node）" : "添加节点（Add Node）")}
      open={open}
      width={650}
      okText="保存节点"
      cancelText="取消"
      onCancel={onCancel}
      onOk={async () => {
        try {
          onSave(await form.validateFields());
        } catch {}
      }}
      destroyOnClose
    >
      <Form
        form={form}
        layout="vertical"
        className="node-form"
        requiredMark={false}
      >
        <div className="two-cols">
          <Form.Item
            name="name"
            label="节点名称（name）"
            rules={[
              { required: true, message: "请输入节点名称" },
              {
                validator: (_, value) =>
                  value && names.includes(value) && value !== node?.name
                    ? Promise.reject(new Error("节点名称已存在"))
                    : Promise.resolve(),
              },
            ]}
          >
            <Input />
          </Form.Item>
          <Form.Item
            name="address"
            label="SSH 地址（address）"
            rules={[{ required: true, message: "请输入 SSH 地址" }]}
          >
            <Input placeholder="节点 IP 或可解析域名" />
          </Form.Item>
        </div>
        <div className="two-cols">
          <Form.Item
            name="internalAddress"
            label="节点内网地址（internalAddress）"
            extra="留空时使用 SSH 地址"
          >
            <Input placeholder="用于集群内部通信" />
          </Form.Item>
          <Form.Item name="gpu" label="GPU 类型（gpu）">
            <Select options={gpuOptions} />
          </Form.Item>
        </div>
        <Form.Item
          name="roles"
          label="节点角色（roleGroups）"
          rules={[{ required: true, message: "至少选择一个角色" }]}
        >
          <Checkbox.Group options={roles} />
        </Form.Item>
        <NodeAuthenticationFields form={form} />
        <AdvancedConfiguration>
        <div className="two-cols">
          <Form.Item name="arch" label="CPU 架构（arch）">
            <Select allowClear options={[{ value: "amd64", label: "amd64" }, { value: "arm64", label: "arm64" }]} />
          </Form.Item>
          <Form.Item name="timeout" label="SSH 超时（秒，timeout）">
            <InputNumber className="full-width" />
          </Form.Item>
        </div>
        <Form.Item name="labels" label="节点标签（labels）">
          <MapInput label="节点标签（labels）" />
        </Form.Item>
        </AdvancedConfiguration>
      </Form>
    </Modal>
  );
}

export function nodeConfig({ roles: _roles, auth, ...fields }) {
  const host = { ...fields, internalAddress: fields.internalAddress || fields.address };
  if (auth !== "key") delete host.privateKeyPath;
  if (auth !== "inline") delete host.privateKey;
  if (!host.gpu) delete host.gpu;
  return host;
}

export function NodeAuthenticationFields({ form }) {
  const auth = Form.useWatch("auth", form);
  return (
    <>
      <Divider orientation="left" plain>
        SSH 认证（SSH Authentication）
      </Divider>
      <div className="two-cols">
        <Form.Item name="user" label="SSH 用户（user）" rules={[{ required: true }]}>
          <Input />
        </Form.Item>
        <Form.Item name="port" label="SSH 端口（port）">
          <InputNumber min={1} max={65535} className="full-width" />
        </Form.Item>
      </div>
      <Form.Item name="auth" label="认证方式（Authentication）">
        <Segmented
          options={[
            { value: "password", label: "密码" },
            { value: "key", label: "私钥文件" },
            { value: "inline", label: "私钥内容" },
          ]}
        />
      </Form.Item>
      <Form.Item
        name="password"
        label={auth === "password" ? "SSH / sudo 密码（password）" : "sudo 密码（password，可选）"}
        rules={auth === "password" ? [{ required: true, message: "请输入密码" }] : []}
      >
        <Input.Password autoComplete="new-password" />
      </Form.Item>
      {auth === "key" && (
        <Form.Item
          name="privateKeyPath"
          label="安装机上的私钥路径（privateKeyPath）"
          rules={[{ required: true }]}
        >
          <Input />
        </Form.Item>
      )}
      {auth === "inline" && (
        <Form.Item
          name="privateKey"
          label="SSH 私钥（privateKey）"
          rules={[{ required: true }]}
        >
          <Input.TextArea rows={4} className="mono" />
        </Form.Item>
      )}
    </>
  );
}
