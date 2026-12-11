#!/usr/bin/env bash
set -euo pipefail
source "${1:?parameters.sh}"
source "$ANI_COMMON_WORK_DIR/common.sh"
"${KUBE[@]}" apply -f "$ANI_WORK_DIR/kfp-rbac/"
