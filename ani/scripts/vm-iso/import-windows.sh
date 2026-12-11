#!/usr/bin/env bash
# 兼容原命令；与其他ISO共用同一个入口。
set -euo pipefail
tool_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
exec bash "$tool_dir/import-media.sh" "$tool_dir/windows.env" "$@"
