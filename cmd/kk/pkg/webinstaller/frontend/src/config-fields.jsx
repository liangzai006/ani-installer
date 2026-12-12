import React, { useEffect, useState } from "react";
import { Alert, Button, Card, Form, Input, Space, Switch } from "antd";
import { DeleteOutlined, PlusOutlined } from "@ant-design/icons";
import { parseDocument, stringify } from "yaml";

export function Field({ label, configKey, help, children }) {
  return (
    <Form.Item
      label={configKey ? `${label}（${configKey}）` : label}
      extra={help}
    >
      {children}
    </Form.Item>
  );
}

export function Section({ title, description, children, extra }) {
  return (
    <Card className="section" title={title} extra={extra}>
      {description && <p className="section-description">{description}</p>}
      {children}
    </Card>
  );
}

export function AdvancedConfiguration({ children }) {
  const [expanded, setExpanded] = useState(false);
  return (
    <div className="space-bottom">
      <Button
        type="link"
        className="advanced-toggle"
        aria-expanded={expanded}
        onClick={() => setExpanded(!expanded)}
      >
        {expanded ? "收起高级选项（Advanced）" : "高级选项（Advanced）"}
      </Button>
      <div hidden={!expanded} className="space-top">
        {children}
      </div>
    </div>
  );
}

export function StringArrayInput({ value = [], onChange, label, addLabel }) {
  return (
    <ObjectArrayInput
      value={value}
      onChange={onChange}
      label={label}
      addLabel={addLabel}
      initialItem=""
      renderItem={(name, index) => (
        <Form.Item name={name} noStyle>
          <Input aria-label={`${label} ${index + 1}`} />
        </Form.Item>
      )}
    />
  );
}

export function ObjectArrayInput({
  value = [],
  onChange,
  label,
  renderItem,
  initialItem = {},
  addLabel,
}) {
  const [form] = Form.useForm();
  useEffect(() => {
    if (
      JSON.stringify(form.getFieldValue("items") || []) !==
      JSON.stringify(value)
    )
      form.setFieldsValue({ items: value });
  }, [form, value]);
  return (
    <Form
      form={form}
      component={false}
      layout="vertical"
      initialValues={{ items: value }}
      onValuesChange={(_, fields) => onChange(fields.items || [])}
    >
      <Form.List name="items">
        {(fields, { add, remove }) => (
          <Space direction="vertical" className="full-width">
            {fields.map((field, index) => (
              <div className="config-array-row" key={field.key}>
                <div className="config-array-fields">
                  {renderItem(field.name, index)}
                </div>
                <Button
                  aria-label={`删除${label} ${index + 1}`}
                  icon={<DeleteOutlined />}
                  onClick={() => remove(field.name)}
                />
              </div>
            ))}
            <Button
              type="dashed"
              icon={<PlusOutlined />}
              onClick={() => add(initialItem)}
            >
              {addLabel || `添加${label}`}
            </Button>
          </Space>
        )}
      </Form.List>
    </Form>
  );
}

export function MapInput({ value = {}, onChange, label, boolean = false }) {
  const [form] = Form.useForm();
  const entries = (items) =>
    Object.fromEntries(
      (items || [])
        .filter((item) => item?.key)
        .map(({ key, value }) => [key, value ?? (boolean ? false : "")]),
    );
  useEffect(() => {
    if (
      JSON.stringify(entries(form.getFieldValue("items"))) !==
      JSON.stringify(value)
    )
      form.setFieldsValue({
        items: Object.entries(value).map(([key, value]) => ({ key, value })),
      });
  }, [form, value]);
  return (
    <Form
      form={form}
      component={false}
      layout="vertical"
      initialValues={{
        items: Object.entries(value).map(([key, value]) => ({ key, value })),
      }}
      onValuesChange={(_, fields) => onChange(entries(fields.items))}
    >
      <Form.List name="items">
        {(fields, { add, remove }) => (
          <Space direction="vertical" className="full-width">
            {fields.map((field, index) => (
              <Space.Compact block key={field.key}>
                <Form.Item name={[field.name, "key"]} noStyle>
                  <Input
                    aria-label={`${label}键 ${index + 1}`}
                    placeholder="名称"
                  />
                </Form.Item>
                <Form.Item
                  name={[field.name, "value"]}
                  valuePropName={boolean ? "checked" : "value"}
                  noStyle
                >
                  {boolean ? (
                    <Switch
                      aria-label={`${label}值 ${index + 1}`}
                      checkedChildren="true"
                      unCheckedChildren="false"
                    />
                  ) : (
                    <Input
                      aria-label={`${label}值 ${index + 1}`}
                      placeholder="值"
                    />
                  )}
                </Form.Item>
                <Button
                  aria-label={`删除${label} ${index + 1}`}
                  icon={<DeleteOutlined />}
                  onClick={() => remove(field.name)}
                />
              </Space.Compact>
            ))}
            <Button
              type="dashed"
              icon={<PlusOutlined />}
              onClick={() => add({ key: "", value: boolean ? false : "" })}
            >
              添加{label}
            </Button>
          </Space>
        )}
      </Form.List>
    </Form>
  );
}

// Raw Kubernetes configuration keeps its native YAML structure.
export function NativeValueInput({ value, onChange, label }) {
  const serialized = value === undefined ? "" : stringify(value);
  const [text, setText] = useState(serialized);
  const [error, setError] = useState("");
  useEffect(() => {
    setText(serialized);
    setError("");
  }, [serialized]);
  return (
    <>
      <Input.TextArea
        aria-label={label}
        className="mono"
        autoSize={{ minRows: 4, maxRows: 12 }}
        value={text}
        onChange={(event) => {
          setText(event.target.value);
          setError("");
        }}
      />
      <Button
        className="space-top"
        size="small"
        onClick={() => {
          const doc = parseDocument(text);
          if (doc.errors.length) {
            setError(doc.errors[0].message);
            return;
          }
          onChange(text.trim() ? doc.toJS() : undefined);
        }}
      >
        应用此项配置
      </Button>
      {error && <Alert className="space-top" type="error" message={error} />}
    </>
  );
}
