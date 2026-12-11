#!/usr/bin/env bash
set -euo pipefail
source "${1:?parameters.sh}"
source "$ANI_COMMON_WORK_DIR/common.sh"
temporary=$(mktemp -d "$ANI_WORK_DIR/platform-map.XXXXXXXX")
cleanup() { rm -f "$temporary/template.json" "$temporary/platform.json" "$temporary/map.json"; rmdir "$temporary" 2>/dev/null || true; }
trap cleanup EXIT
jq --slurpfile bootstrap "$ANI_WORK_DIR/bootstrap.json" '.bootstrap=$bootstrap[0]' "$ANI_WORK_DIR/platform-template.json" > "$temporary/template.json"
python3 "$ANI_WORK_DIR/environment/platform_config.py" --template "$temporary/template.json" --bundle "$ANI_WORK_DIR/sealed" --output "$temporary/platform.json"
digest=$(sha256sum "$temporary/platform.json" | cut -d' ' -f1)
name="modeldev-platform-${digest:0:12}"
jq -nc --arg name "$name" --arg namespace "$ANI_NAMESPACE" --rawfile platform "$temporary/platform.json" \
  '{apiVersion:"v1",kind:"ConfigMap",metadata:{name:$name,namespace:$namespace,labels:{"ani.io/managed-by":"ani-modeldev-service"}},immutable:true,data:{"platform.json":$platform}}' > "$temporary/map.json"
"${KUBE[@]}" apply -f "$temporary/map.json"
jq -nc --arg name "$name" --arg digest "$digest" '{configMap:$name,sha256:$digest}' > "$ANI_WORK_DIR/platform-reference.json"
