#!/usr/bin/env bash
# 一份介质配置对应一次导入；数据导入和登记仍使用原脚本。
set -euo pipefail
tool_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
media_config=${1:?用法：bash import-media.sh <介质.env> [原脚本参数]}
shift
set -a
source "${ISO_IMPORT_CONFIG:-$tool_dir/site.env}"
source "$media_config"
set +a
export VM_GRANT_ACCESS_SCRIPT="$tool_dir/grant-vm-access.sh"
export VM_ISO_CONFIG_LOADED=1
exec bash "$tool_dir/vm-image-import-fixed.sh" "$@"
