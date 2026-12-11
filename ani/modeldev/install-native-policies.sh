#!/usr/bin/env bash
set -euo pipefail
source "${1:?parameters.sh}"
input=${2:?native-policy-input.json}
source "$ANI_COMMON_WORK_DIR/common.sh"
bash "$ANI_WORK_DIR/render-native-policy.sh" "$1" "$input" "$ANI_WORK_DIR/native-policies.json"
"${KUBE[@]}" apply -f "$ANI_WORK_DIR/native-policies.json"
