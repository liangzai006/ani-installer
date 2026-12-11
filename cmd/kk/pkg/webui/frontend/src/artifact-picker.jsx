import React, { useEffect, useState } from "react";
import { Alert, Button, Input, Modal, Space, Table } from "antd";
import { ArrowUpOutlined, FileOutlined, FolderOutlined } from "@ant-design/icons";

export function ArtifactPicker({ open, initialDirectory, browse, onCancel, onSelect }) {
  const [listing, setListing] = useState({ directory: "", parent: "", entries: [] });
  const [directory, setDirectory] = useState("");
  const [selected, setSelected] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");

  async function readDirectory(path) {
    setLoading(true);
    setSelected("");
    setError("");
    try {
      const result = await browse(path);
      setListing(result);
      setDirectory(result.directory);
    } catch (e) {
      setError(e.message);
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    if (open) readDirectory(initialDirectory);
  }, [open, initialDirectory]);

  return (
    <Modal
      title="选择离线包（Select Artifact）"
      open={open}
      width={840}
      okText="选择此文件"
      cancelText="取消"
      okButtonProps={{ disabled: !selected || loading }}
      onOk={() => onSelect(selected)}
      onCancel={onCancel}
    >
      <Space.Compact block className="space-bottom">
        <Button
          icon={<ArrowUpOutlined />}
          disabled={loading || listing.directory === listing.parent}
          onClick={() => readDirectory(listing.parent)}
        >
          上级目录
        </Button>
        <Input
          aria-label="离线包所在目录"
          value={directory}
          onChange={(e) => setDirectory(e.target.value)}
          onPressEnter={() => readDirectory(directory)}
        />
        <Button loading={loading} onClick={() => readDirectory(directory)}>打开目录</Button>
      </Space.Compact>
      {error && <Alert type="error" showIcon message={error} className="space-bottom" />}
      <Table
        size="small"
        rowKey="path"
        loading={loading}
        dataSource={listing.entries}
        pagination={false}
        scroll={{ y: 360 }}
        locale={{ emptyText: "此目录为空" }}
        rowSelection={{
          type: "radio",
          selectedRowKeys: selected ? [selected] : [],
          onChange: ([path]) => setSelected(path),
          getCheckboxProps: (entry) => ({ disabled: entry.directory }),
        }}
        onRow={(entry) => ({
          onClick: () => { if (!entry.directory) setSelected(entry.path); },
        })}
        columns={[
          {
            title: "名称（Name）",
            render: (_, entry) => (
              <Button
                type="link"
                icon={entry.directory ? <FolderOutlined /> : <FileOutlined />}
                onClick={() => entry.directory ? readDirectory(entry.path) : setSelected(entry.path)}
              >
                {entry.name}
              </Button>
            ),
          },
          {
            title: "类型（Type）",
            width: 110,
            render: (_, entry) => entry.directory ? "文件夹" : "文件",
          },
        ]}
      />
    </Modal>
  );
}
