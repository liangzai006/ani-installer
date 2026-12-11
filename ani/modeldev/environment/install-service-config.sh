#!/usr/bin/env bash
set -euo pipefail
source "${1:?parameters.sh}"
source "$ANI_COMMON_WORK_DIR/common.sh"
temporary=$(mktemp -d "$ANI_WORK_DIR/service-config.XXXXXXXX")
cleanup() { rm -f "$temporary/config.json" "$temporary/configmap.json"; rmdir "$temporary" 2>/dev/null || true; }
trap cleanup EXIT
jq --slurpfile platform "$ANI_WORK_DIR/platform-reference.json" \
  '.runtime.tenant_environment_file="/etc/modeldev-platform/platform.json" | .runtime.tenant_environment_sha256=$platform[0].sha256' \
  "$ANI_WORK_DIR/runtime-config.json" > "$temporary/config.json"
digest=$(sha256sum "$temporary/config.json" | cut -d' ' -f1)
name="ani-modeldev-config-${digest:0:12}"
jq -nc --arg name "$name" --arg namespace "$ANI_NAMESPACE" --rawfile config "$temporary/config.json" \
  '{apiVersion:"v1",kind:"ConfigMap",metadata:{name:$name,namespace:$namespace},immutable:true,data:{"config.yaml":$config}}' > "$temporary/configmap.json"
"${KUBE[@]}" apply -f "$temporary/configmap.json"
jq --arg name "$name" --arg digest "$digest" --slurpfile materials "$ANI_WORK_DIR/materials-reference.json" --slurpfile platform "$ANI_WORK_DIR/platform-reference.json" \
  '.configMap=$name | .configSHA256=$digest | .materials=$materials[0] | .platform=$platform[0]' \
  "$ANI_WORK_DIR/service-references.json" > "$ANI_WORK_DIR/service-install.json"
