#!/usr/bin/env bash
set -euo pipefail
source "${1:?parameters.sh}"
source "$ANI_COMMON_WORK_DIR/common.sh"
bundle="$ANI_WORK_DIR/sealed"
digest=$(sha256sum "$bundle/manifest.json" | cut -d' ' -f1)
name="modeldev-materials-${digest:0:12}"
temporary=$(mktemp -d "$ANI_WORK_DIR/material-map.XXXXXXXX")
cleanup() { rm -f "$temporary/map.json" "$temporary/next.json"; rmdir "$temporary" 2>/dev/null || true; }
trap cleanup EXIT
jq -nc --arg name "$name" --arg namespace "$ANI_NAMESPACE" \
  '{apiVersion:"v1",kind:"ConfigMap",metadata:{name:$name,namespace:$namespace,labels:{"ani.io/managed-by":"ani-modeldev-service"}},immutable:true,data:{}}' > "$temporary/map.json"
files=(manifest.json builtin.mlp.cpu.json builtin.mlp.gpu.json builtin.sft_lora.cpu.json builtin.sft_lora.gpu.json)
for profile in modeldev-mlp-cpu modeldev-mlp-gpu modeldev-sft-lora-cpu modeldev-sft-lora-gpu; do files+=("ir/$profile.yaml"); done
for file in "${files[@]}"; do
  key=${file//\//__}
  jq --arg key "$key" --rawfile value "$bundle/$file" '.data[$key]=$value' "$temporary/map.json" > "$temporary/next.json"
  mv "$temporary/next.json" "$temporary/map.json"
done
"${KUBE[@]}" apply -f "$temporary/map.json"
jq -nc --arg name "$name" --arg digest "$digest" '{configMap:$name,sha256:$digest}' > "$ANI_WORK_DIR/materials-reference.json"
