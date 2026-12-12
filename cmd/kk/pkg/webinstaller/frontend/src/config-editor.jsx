import React from "react";
import { Alert, Input } from "antd";

export function NativeConfigEditor({ value, error, onChange }) {
  return (
    <>
      <p className="muted">
        导出文件保留当前 YAML 中填写的凭据和脱敏占位符。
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
