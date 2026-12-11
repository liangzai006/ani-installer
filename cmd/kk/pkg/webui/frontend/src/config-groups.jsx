import React, { useEffect } from "react";
import {
  Button,
  Card,
  Form,
  Input,
  InputNumber,
  Select,
  Space,
  Switch,
} from "antd";
import { DeleteOutlined, PlusOutlined } from "@ant-design/icons";
import {
  AdvancedConfiguration,
  Field,
  MapInput,
  NativeValueInput,
  ObjectArrayInput,
  Section,
  StringArrayInput,
} from "./config-fields.jsx";

export const configGroups = [
  { key: "metadata", label: "集群信息", english: "metadata" },
  { key: "hosts", label: "节点与角色", english: "hosts / roleGroups" },
  {
    key: "controlPlaneEndpoint",
    label: "控制面入口",
    english: "controlPlaneEndpoint",
  },
  { key: "kubernetes", label: "Kubernetes", english: "kubernetes" },
  { key: "system", label: "系统配置", english: "system" },
  { key: "etcd", label: "Etcd", english: "etcd" },
  { key: "network", label: "集群网络", english: "network" },
  { key: "storage", label: "集群存储", english: "storage" },
  { key: "dns", label: "DNS", english: "dns" },
  { key: "registry", label: "镜像仓库", english: "registry" },
  { key: "ani", label: "ANI", english: "ani" },
  { key: "installation", label: "安装选项", english: "Install Options" },
];

function fields({ val, set, remove, defaults = {} }) {
  const clear = (path) => remove(path.split("."));
  const placeholder = (path) =>
    defaults[path] === undefined ? undefined : `KK 默认：${defaults[path]}`;
  return {
    text: (path, label) => (
      <Field
        key={path}
        label={label}
        configKey={path.replace(/^spec\.[^.]+\./, "")}
      >
        <Input
          aria-label={path}
          value={val(path)}
          placeholder={placeholder(path)}
          onChange={(e) => set(path, e.target.value)}
        />
      </Field>
    ),
    multiline: (path, label) => (
      <Field
        key={path}
        label={label}
        configKey={path.replace(/^spec\.[^.]+\./, "")}
      >
        <Input.TextArea
          aria-label={path}
          className="mono"
          autoSize={{ minRows: 3, maxRows: 10 }}
          value={val(path)}
          onChange={(e) => set(path, e.target.value)}
        />
      </Field>
    ),
    number: (path, label) => (
      <Field
        key={path}
        label={label}
        configKey={path.replace(/^spec\.[^.]+\./, "")}
      >
        <InputNumber
          aria-label={path}
          className="full-width"
          value={val(path, null)}
          placeholder={placeholder(path)}
          onChange={(v) => (v === null ? clear(path) : set(path, v))}
        />
      </Field>
    ),
    boolean: (path, label) => (
      <Field
        key={path}
        label={label}
        configKey={path.replace(/^spec\.[^.]+\./, "")}
      >
        <Select
          aria-label={path}
          className="full-width"
          value={val(path, null) === null ? "default" : String(val(path))}
          options={[
            { value: "default", label: "沿用默认值" },
            { value: "true", label: "启用" },
            { value: "false", label: "关闭" },
          ]}
          onChange={(v) =>
            v === "default" ? clear(path) : set(path, v === "true")
          }
        />
      </Field>
    ),
    choice: (path, label, options) => (
      <Field
        key={path}
        label={label}
        configKey={path.replace(/^spec\.[^.]+\./, "")}
      >
        <Select
          aria-label={path}
          className="full-width"
          value={val(path, null) ?? undefined}
          placeholder={placeholder(path)}
          allowClear
          options={options.map((v) =>
            typeof v === "string" ? { value: v, label: v } : v,
          )}
          onChange={(v) => (v === undefined ? clear(path) : set(path, v))}
        />
      </Field>
    ),
    array: (path, label) => (
      <Field
        key={path}
        label={label}
        configKey={path.replace(/^spec\.[^.]+\./, "")}
      >
        <StringArrayInput
          label={label}
          value={val(path, [])}
          onChange={(v) => set(path, v)}
        />
      </Field>
    ),
    map: (path, label, boolean = false) => (
      <Field
        key={path}
        label={label}
        configKey={path.replace(/^spec\.[^.]+\./, "")}
      >
        <MapInput
          label={label}
          value={val(path, {})}
          boolean={boolean}
          onChange={(v) => set(path, v)}
        />
      </Field>
    ),
    native: (path, label) => (
      <Field
        key={path}
        label={label}
        configKey={path.replace(/^spec\.[^.]+\./, "")}
      >
        <NativeValueInput
          label={path}
          value={val(path, null) ?? undefined}
          onChange={(v) => (v === undefined ? clear(path) : set(path, v))}
        />
      </Field>
    ),
  };
}

export function ClusterInformation(props) {
  const f = fields(props);
  return (
    <Section title="集群信息（metadata）">
      {f.text("metadata.name", "集群名称")}
    </Section>
  );
}

export function ControlPlaneConfiguration(props) {
  const { val } = props;
  const f = fields(props);
  const lb = val("spec.controlPlaneEndpoint.internalLoadbalancer", "");
  return (
    <Section title="控制面入口（controlPlaneEndpoint）">
      <div className="two-cols">
        <Field label="负载均衡方式" configKey="internalLoadbalancer">
          <Select
            aria-label="负载均衡方式"
            className="full-width"
            value={lb}
            options={[
              { value: "haproxy", label: "HAProxy" },
              { value: "kube-vip", label: "kube-vip" },
              { value: "", label: "不使用内部负载均衡" },
            ]}
            onChange={(v) =>
              props.patch([
                ["spec.controlPlaneEndpoint.internalLoadbalancer", v],
                ...(v === "haproxy"
                  ? [["spec.controlPlaneEndpoint.address", ""]]
                  : []),
              ])
            }
          />
        </Field>
        {lb !== "haproxy" &&
          f.text(
            "spec.controlPlaneEndpoint.address",
            lb === "kube-vip" ? "控制面 VIP" : "控制面地址",
          )}
      </div>
      <AdvancedConfiguration>
        <div className="two-cols">
          {f.text("spec.controlPlaneEndpoint.domain", "入口域名")}
          {f.number("spec.controlPlaneEndpoint.port", "入口端口")}
          {lb === "kube-vip" &&
            f.choice(
              "spec.controlPlaneEndpoint.kubevip.mode",
              "kube-vip 模式",
              ["ARP", "BGP"],
            )}
          {f.boolean(
            "spec.controlPlaneEndpoint.externalDNS",
            "使用外部 DNS 解析控制面域名",
          )}
        </div>
      </AdvancedConfiguration>
    </Section>
  );
}

export function KubernetesConfiguration(props) {
  const f = fields(props);
  const base = "spec.kubernetes.";
  return (
    <>
      <Section title="Kubernetes">
        <div className="two-cols">
          {f.text(base + "version", "Kubernetes 版本")}
          {f.choice(base + "containerManager", "容器运行时", [
            "containerd",
            "docker",
            "crio",
            "isula",
          ])}
          {f.boolean(base + "autoRenewCerts", "自动续期证书")}
          {f.boolean(base + "nodelocaldns", "NodeLocalDNS")}
          {f.boolean(base + "nodeFeatureDiscovery.enabled", "节点特性发现")}
        </div>
      </Section>
      <AdvancedConfiguration>
        <Section title="集群参数（Cluster Parameters）">
          <div className="two-cols">
            {f.text(base + "type", "集群类型")}
            {f.text(base + "clusterName", "集群名称")}
            {f.text(base + "dnsDomain", "集群 DNS 域名")}
            {f.text(base + "containerRuntimeEndpoint", "容器运行时端点")}
            {f.boolean(base + "audit.enabled", "API 审计")}
            {f.choice(base + "proxyMode", "Kube-proxy 模式", [
              "ipvs",
              "iptables",
              "nftables",
            ])}
            {f.boolean(base + "disableKubeProxy", "禁用 Kube-proxy")}
            {f.boolean(base + "masqueradeAll", "Masquerade All")}
            {f.number(base + "maxPods", "每节点最大 Pod 数")}
            {f.number(base + "podPidsLimit", "Pod PID 限制")}
            {f.number(base + "nodeCidrMaskSize", "IPv4 节点 CIDR 掩码长度")}
            {f.number(base + "nodeCidrMaskSizeIPv6", "IPv6 节点 CIDR 掩码长度")}
          </div>
          {f.array(base + "apiserverCertExtraSans", "API Server 证书额外 SAN")}
        </Section>
        <Section title="组件参数（Component Arguments）">
          {[
            ["apiserverArgs", "API Server 参数"],
            ["controllerManagerArgs", "Controller Manager 参数"],
            ["schedulerArgs", "Scheduler 参数"],
            ["kubeletArgs", "Kubelet 参数"],
            ["kubeProxyArgs", "Kube-proxy 参数"],
          ].map(([key, label]) => f.array(base + key, label))}
          {f.map(base + "featureGates", "Feature Gate", true)}
          {f.native(base + "kubeletConfiguration", "Kubelet 配置（原生 YAML）")}
          {f.native(
            base + "kubeProxyConfiguration",
            "Kube-proxy 配置（原生 YAML）",
          )}
        </Section>
      </AdvancedConfiguration>
    </>
  );
}

function ScriptList({ path, label, val, set }) {
  return (
    <Section title={`${label}（${path.split(".").pop()}）`}>
      <ObjectArrayInput
        label="脚本"
        value={val(path, [])}
        onChange={(v) => set(path, v)}
        renderItem={(name) => (
          <>
            <div className="two-cols">
              <Form.Item name={[name, "name"]} label="名称（name）">
                <Input />
              </Form.Item>
              <Form.Item name={[name, "role"]} label="执行角色（role）">
                <Input />
              </Form.Item>
            </div>
            <Form.Item name={[name, "bash"]} label="脚本内容（bash）">
              <Input.TextArea className="mono" rows={4} />
            </Form.Item>
            <Form.Item name={[name, "materials"]} label="材料路径（materials）">
              <StringArrayInput label="材料路径（materials）" />
            </Form.Item>
          </>
        )}
      />
    </Section>
  );
}

export function SystemConfiguration(props) {
  const f = fields(props);
  const servers = props.val("spec.system.ntpServers", []);
  const firstNode = props.hosts[0]?.name;
  return (
    <>
      <Section title="系统配置（system）">
        <div className="two-cols">{f.text("spec.system.timezone", "时区")}</div>
        <Field
          label="NTP 服务器"
          configKey="ntpServers"
          help="默认使用第一台节点"
        >
          <StringArrayInput
            label="NTP 服务器"
            value={servers.length ? servers : firstNode ? [firstNode] : []}
            onChange={(value) => props.set("spec.system.ntpServers", value)}
          />
        </Field>
      </Section>
      <AdvancedConfiguration>
        <Section title="系统参数（System Parameters）">
          {f.boolean("spec.system.skipConfigureOS", "跳过操作系统配置")}
          <div className="two-cols">
            {f.array("spec.system.debs", "DEB 软件包")}
            {f.array("spec.system.rpms", "RPM 软件包")}
          </div>
        </Section>
        <ScriptList
          {...props}
          path="spec.system.preInstall"
          label="安装前脚本"
        />
        <ScriptList
          {...props}
          path="spec.system.postClusterInstall"
          label="集群安装后脚本"
        />
        <ScriptList
          {...props}
          path="spec.system.postInstall"
          label="安装完成后脚本"
        />
      </AdvancedConfiguration>
    </>
  );
}

export function EtcdConfiguration(props) {
  const f = fields(props);
  const base = "spec.etcd.";
  return (
    <>
      <Section title="Etcd">
        <div className="two-cols">
          {f.choice(base + "type", "安装类型", [
            "kubekey",
            "kubeadm",
            "external",
          ])}
        </div>
        {props.val(base + "type") === "external" && (
          <>
            {f.array(base + "external.endpoints", "外部 Etcd 端点")}
            {f.text(base + "external.caFile", "CA 文件")}
            {f.text(base + "external.certFile", "客户端证书文件")}
            {f.text(base + "external.keyFile", "客户端私钥文件")}
          </>
        )}
      </Section>
      <AdvancedConfiguration>
        <Section title="Etcd 存储与端口（Storage / Ports）">
          <div className="two-cols">
            {f.text(base + "dataDir", "数据目录")}
            {f.number(base + "port", "客户端端口")}
            {f.number(base + "peerPort", "节点通信端口")}
          </div>
        </Section>
        <Section title="Etcd 备份（Backup）">
          <div className="two-cols">
            {f.text(base + "backupDir", "备份目录")}
            {f.text(base + "backupScript", "备份脚本目录")}
            {f.number(base + "backupPeriod", "备份周期（分钟）")}
            {f.number(base + "keepBackupNumber", "保留备份数量")}
          </div>
        </Section>
        <Section title="Etcd 参数（Parameters）">
          <div className="two-cols">
            {[
              ["heartbeatInterval", "心跳间隔"],
              ["electionTimeout", "选举超时"],
              ["snapshotCount", "快照触发数量"],
              ["autoCompactionRetention", "自动压缩保留时间"],
              ["quotaBackendBytes", "数据库配额（字节）"],
              ["maxRequestBytes", "最大请求大小（字节）"],
              ["maxSnapshots", "保留快照数量"],
              ["maxWals", "保留 WAL 数量"],
            ].map(([key, label]) => f.number(base + key, label))}
            {f.text(base + "metrics", "指标模式")}
            {f.text(base + "logLevel", "日志级别")}
          </div>
          {f.array(base + "extraArgs", "Etcd 额外参数")}
        </Section>
      </AdvancedConfiguration>
    </>
  );
}

function DNSZones({ path, val, set }) {
  return (
    <ObjectArrayInput
      label="域配置"
      value={val(path, [])}
      onChange={(v) => set(path, v)}
      renderItem={(name) => (
        <>
          <div className="two-cols">
            <Form.Item name={[name, "zones"]} label="域名（zones）">
              <StringArrayInput label="域名（zones）" />
            </Form.Item>
            <Form.Item
              name={[name, "nameservers"]}
              label="DNS 服务器（nameservers）"
            >
              <StringArrayInput label="DNS 服务器（nameservers）" />
            </Form.Item>
          </div>
          <Form.Item name={[name, "cache"]} label="缓存时间（cache）">
            <InputNumber className="full-width" />
          </Form.Item>
          <Form.Item name={[name, "rewrite"]} label="重写规则（rewrite）">
            <StringArrayInput label="重写规则（rewrite）" />
          </Form.Item>
        </>
      )}
    />
  );
}

export function DNSConfiguration(props) {
  const f = fields(props);
  return (
    <>
      <Section title="域名映射（Hosts）">
        {f.multiline("spec.dns.dnsEtcHosts", "节点与 Pod 域名映射")}
        {f.multiline("spec.dns.nodeEtcHosts", "仅节点域名映射")}
      </Section>
      <AdvancedConfiguration>
        <Section title="CoreDNS">
          {f.array("spec.dns.coredns.upstreamDNSServers", "上游 DNS 服务器")}
          {f.multiline(
            "spec.dns.coredns.additionalConfigs",
            "附加 Corefile 配置",
          )}
          {f.multiline("spec.dns.coredns.rewriteBlock", "重写配置")}
          <Field label="外部域" configKey="externalZones">
            <DNSZones {...props} path="spec.dns.coredns.externalZones" />
          </Field>
        </Section>
        <Section title="NodeLocalDNS">
          <Field label="外部域" configKey="externalZones">
            <DNSZones {...props} path="spec.dns.nodelocaldns.externalZones" />
          </Field>
        </Section>
      </AdvancedConfiguration>
    </>
  );
}

export function RegistryAuthentication({ value, registry, onChange }) {
  const [form] = Form.useForm();
  const entries = (items) =>
    Object.fromEntries(
      (items || [])
        .filter((item) => item?.host)
        .map(({ host, ...auth }) => [host, auth]),
    );
  useEffect(() => {
    if (
      JSON.stringify(entries(form.getFieldValue("items"))) !==
      JSON.stringify(value)
    )
      form.setFieldsValue({
        items: Object.entries(value).map(([host, auth]) => ({ ...auth, host })),
      });
  }, [form, value]);
  return (
    <Section title="仓库认证与证书（auths）">
      <Form
        form={form}
        component={false}
        layout="vertical"
        initialValues={{
          items: Object.entries(value).map(([host, auth]) => ({
            ...auth,
            host,
          })),
        }}
        onValuesChange={(_, fields) => onChange(entries(fields.items))}
      >
        <Form.List name="items">
          {(items, { add, remove }) => (
            <Space direction="vertical" className="full-width">
              {items.map((item, index) => (
                <Card
                  size="small"
                  key={item.key}
                  title={`仓库 ${index + 1}（Registry）`}
                  extra={
                    <Button
                      aria-label={`删除仓库认证 ${index + 1}`}
                      type="text"
                      icon={<DeleteOutlined />}
                      onClick={() => remove(item.name)}
                    />
                  }
                >
                  <Form.Item
                    name={[item.name, "host"]}
                    label="仓库域名或 IP:端口（Registry Host）"
                  >
                    <Input aria-label={`认证仓库 ${index + 1}`} />
                  </Form.Item>
                  <div className="two-cols">
                    <Form.Item
                      name={[item.name, "username"]}
                      label="用户名（username）"
                    >
                      <Input aria-label={`仓库用户名 ${index + 1}`} />
                    </Form.Item>
                    <Form.Item
                      name={[item.name, "password"]}
                      label="密码（password）"
                    >
                      <Input.Password
                        aria-label={`仓库密码 ${index + 1}`}
                        autoComplete="new-password"
                      />
                    </Form.Item>
                  </div>
                  <AdvancedConfiguration>
                    <Form.Item
                      name={[item.name, "certsPath"]}
                      label="证书目录（certsPath）"
                    >
                      <Input aria-label={`仓库证书目录 ${index + 1}`} />
                    </Form.Item>
                    <div className="two-cols">
                      {[
                        ["skipTLSVerify", "跳过 TLS 校验"],
                        ["plainHTTP", "使用 HTTP"],
                      ].map(([key, label]) => (
                        <Form.Item
                          key={key}
                          name={[item.name, key]}
                          label={`${label}（${key}）`}
                          valuePropName="checked"
                        >
                          <Switch />
                        </Form.Item>
                      ))}
                      {[
                        ["caFile", "CA 文件"],
                        ["certFile", "客户端证书"],
                        ["keyFile", "客户端私钥"],
                      ].map(([key, label]) => (
                        <Form.Item
                          key={key}
                          name={[item.name, key]}
                          label={`${label}（${key}）`}
                        >
                          <Input />
                        </Form.Item>
                      ))}
                    </div>
                  </AdvancedConfiguration>
                </Card>
              ))}
              <Button
                type="dashed"
                icon={<PlusOutlined />}
                onClick={() =>
                  add({
                    host: value[registry] ? "" : registry,
                    username: "admin",
                    password: "Harbor12345",
                  })
                }
              >
                添加仓库认证
              </Button>
            </Space>
          )}
        </Form.List>
      </Form>
    </Section>
  );
}

export function RegistryConfiguration(props) {
  const f = fields(props);
  const { val, set } = props;
  const mirrors = val("spec.registry.remoteMirrors", {});
  return (
    <>
      <RegistryAuthentication
        value={val("spec.registry.auths", {})}
        registry={val("spec.registry.privateRegistry")}
        onChange={(v) => set("spec.registry.auths", v)}
      />
      <AdvancedConfiguration>
        <Section title="运行时数据目录（Runtime Data Directories）">
          <div className="two-cols">
            {f.text("spec.registry.containerdDataDir", "Containerd 数据目录")}
            {f.text("spec.registry.dockerDataDir", "Docker 数据目录")}
            {f.text("spec.registry.bridgeIP", "Docker 网桥地址")}
          </div>
        </Section>
        <Section title="镜像映射（Image Mapping）">
          {f.array("spec.registry.registryMirrors", "镜像加速地址")}
          {f.array("spec.registry.insecureRegistries", "非安全仓库")}
          {f.text("spec.registry.namespaceOverride", "命名空间覆盖")}
          {f.choice(
            "spec.registry.namespaceRewrite.policy",
            "命名空间改写策略",
            ["changePrefix"],
          )}
          {f.array("spec.registry.namespaceRewrite.src", "源命名空间")}
          {f.text("spec.registry.namespaceRewrite.dest", "目标命名空间")}
          <Field label="远程镜像映射" configKey="remoteMirrors">
            <MapInput
              label="远程镜像映射"
              value={Object.fromEntries(
                Object.entries(mirrors).map(([host, mirror]) => [
                  host,
                  mirror.endpoint,
                ]),
              )}
              onChange={(v) =>
                set(
                  "spec.registry.remoteMirrors",
                  Object.fromEntries(
                    Object.entries(v).map(([host, endpoint]) => [
                      host,
                      { ...mirrors[host], endpoint },
                    ]),
                  ),
                )
              }
            />
          </Field>
        </Section>
      </AdvancedConfiguration>
    </>
  );
}

export function StorageConfiguration(props) {
  const f = fields(props);
  return (
    <AdvancedConfiguration>
      <Section title="存储选项（Storage Options）">
        <div className="two-cols">
          {props.ceph &&
            f.boolean(
              "spec.storage.ceph.makeDefaultStorageClass",
              "Ceph 块存储设为默认存储类",
            )}
          {!props.ceph &&
            f.text("spec.storage.openebs.basePath", "Local 存储目录")}
        </div>
      </Section>
    </AdvancedConfiguration>
  );
}

export function NetworkConfiguration(props) {
  const f = fields(props);
  return (
    <AdvancedConfiguration>
      <Section title="网络选项（Network Options）">
        <div className="two-cols">
          {f.text("spec.network.plugin", "网络插件")}
          {f.boolean("spec.network.multusCNI.enabled", "Multus 多网卡")}
        </div>
        {f.array("spec.network.kcn.managedDevices", "KCN 管理设备")}
      </Section>
    </AdvancedConfiguration>
  );
}

export function ANIConfiguration(props) {
  const f = fields(props);
  const { val, set, hosts } = props;
  return (
    <AdvancedConfiguration>
      <Section title="Resource">
        {f.array("spec.ani.resource.vpcCIDRs", "VPC 网段")}
        <div className="two-cols">
          {f.array("spec.ani.resource.tenantNamespaces", "租户命名空间")}
          {f.array("spec.ani.resource.mediaNamespaces", "媒体命名空间")}
        </div>
        {f.boolean("spec.ani.resource.instance.enabled", "Instance")}
      </Section>
      <Section title="虚拟机（vm）">
        <div className="two-cols">
          {f.boolean("spec.ani.resource.vm.enabled", "启用虚拟机")}
          {f.text("spec.ani.resource.vm.mediaStorageClass", "媒体存储类")}
        </div>
        {f.array("spec.ani.resource.vm.defaultDNSServers", "虚拟机默认 DNS")}
        {f.text(
          "spec.ani.resource.vm.imageUpload.externalUploadOrigin",
          "镜像上传外部入口",
        )}
      </Section>
      <Section title="推理配置（inference）">
        {f.boolean("spec.ani.inference.aiProxy.enabled", "AI Proxy")}
        <Field label="宿主机目录挂载" configKey="hostPathMounts">
          <ObjectArrayInput
            label="目录挂载"
            value={val("spec.ani.inference.hostPathMounts", [])}
            onChange={(v) => set("spec.ani.inference.hostPathMounts", v)}
            renderItem={(name) => (
              <>
                <div className="two-cols">
                  <Form.Item
                    name={[name, "host_path"]}
                    label="宿主机路径（host_path）"
                  >
                    <Input />
                  </Form.Item>
                  <Form.Item
                    name={[name, "mount_path"]}
                    label="容器内路径（mount_path）"
                  >
                    <Input />
                  </Form.Item>
                </div>
                <Form.Item
                  name={[name, "read_only"]}
                  label="只读挂载（read_only）"
                  valuePropName="checked"
                >
                  <Switch />
                </Form.Item>
              </>
            )}
          />
        </Field>
        <Field label="宿主机目录授权" configKey="hostPathGrants">
          <ObjectArrayInput
            label="目录授权"
            value={val("spec.ani.inference.hostPathGrants", [])}
            onChange={(v) => set("spec.ani.inference.hostPathGrants", v)}
            renderItem={(name) => (
              <>
                <div className="two-cols">
                  <Form.Item
                    name={[name, "tenant_id"]}
                    label="租户 ID（tenant_id）"
                  >
                    <InputNumber className="full-width" />
                  </Form.Item>
                  <Form.Item name={[name, "actor"]} label="操作身份（actor）">
                    <Input />
                  </Form.Item>
                </div>
                <Form.Item
                  name={[name, "node_names"]}
                  label="节点（node_names）"
                >
                  <Select
                    mode="tags"
                    options={hosts.map((host) => ({
                      value: host.name,
                      label: host.name,
                    }))}
                  />
                </Form.Item>
                <Form.Item
                  name={[name, "directories"]}
                  label="授权目录（directories）"
                >
                  <StringArrayInput label="授权目录（directories）" />
                </Form.Item>
              </>
            )}
          />
        </Field>
      </Section>
    </AdvancedConfiguration>
  );
}
