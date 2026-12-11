#!/usr/bin/env bash
# Bind the delivered capability reports to Resource's registered references.
set -euo pipefail
source "${1:?parameters.sh}"
for device in cpu gpu; do
  reference=$(jq -r '.ResolvedReference' "$ANI_WORK_DIR/image-registrations/training_$device.json")
  manifest=$(jq -r --arg key "training_$device" '.[$key].manifest_digest' "$ANI_WORK_DIR/mirrored-images.json")
  report="$ANI_WORK_DIR/runtime-capabilities/${manifest#sha256:}.json"
  output="$ANI_WORK_DIR/runtime-capabilities/$device.json"
  jq --arg reference "$reference" '.capabilities.image_digest=$reference' "$report" > "$output.tmp"
  canonical=$(jq -cS '.capabilities' "$output.tmp")
  hash=$(printf '%s' "$canonical" | sha256sum | cut -d' ' -f1)
  jq --arg hash "$hash" '.capabilities_sha256=$hash' "$output.tmp" > "$output"
  rm -f "$output.tmp"
done
