import React from "react";
import { Alert, Input } from "antd";

export function NativeConfigEditor({ value, error, onChange }) {
  return (
    <>
      <p className="muted">
        表单与 YAML 使用同一份配置。导出文件包含节点认证信息，请妥善保存。
      </p>
      <Input.TextArea
        aria-label="Cluster YAML"
        className="yaml-editor"
        spellCheck={false}
        value={value}
        onChange={(event) => onChange(event.target.value)}
        rows={22}
      />
      {error && <Alert type="error" message={error} className="space-top" />}
    </>
  );
}
