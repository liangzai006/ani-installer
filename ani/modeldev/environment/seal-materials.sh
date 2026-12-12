#!/usr/bin/env bash
set -euo pipefail
mkdir -p "$ANI_WORK_DIR/materials"
profiles=(modeldev-mlp-cpu modeldev-mlp-gpu modeldev-sft-lora-cpu modeldev-sft-lora-gpu)
# The upstream material keeps its reference IDs. The platform configuration leaves
# deployment IDs empty; the service resolves the site's registration at Ensure.
jq --slurpfile reference "$ANI_WORK_DIR/reference-manifest.json" '
  .profiles |= map(. as $compiled |
    ($reference[0].profiles[] | select(.id == $compiled.id)) as $reference |
    . + {pipeline_id:$reference.pipeline_id,version_id:$reference.version_id,
      namespace:$reference.namespace,phase:$reference.phase,
      version_name:("ir-" + .ir_sha256[0:16])})
' "$ANI_WORK_DIR/prepared/prepared.json" > "$ANI_WORK_DIR/material-reference.json"
for profile in "${profiles[@]}"; do
  case "$profile" in
    modeldev-mlp-*) implementation=builtin.mlp; entry=$ANI_COMPILER_HOME/training/train_mlp.py ;;
    modeldev-sft-lora-*) implementation=builtin.sft_lora; entry=$ANI_COMPILER_HOME/training/finetuning/finetune_entry.py ;;
  esac
  device=${profile##*-}
  name="$implementation.$device.json"
  jq -c --arg profile "$profile" --slurpfile reference "$ANI_WORK_DIR/material-reference.json" '
    ($reference[0].profiles[] | select(.id == $profile)) as $profile |
    .pipeline = {phase:$profile.phase,pipeline_id:$profile.pipeline_id,
      pipeline_version_id:$profile.version_id,pipeline_ir_sha256:$profile.ir_sha256}
  ' "$ANI_WORK_DIR/material-facts/$profile.json" > "$ANI_WORK_DIR/material-input.json"
  "$ANI_COMPILER_HOME/renderer" --facts "$ANI_WORK_DIR/material-input.json" \
    --entry "$entry" --mapping "$ANI_COMPILER_HOME/training/finetuning/configuration.py" \
    --output "$ANI_WORK_DIR/materials/$name"
done
jq -nc --arg dir "$ANI_WORK_DIR/materials" '{
  "modeldev-mlp-cpu":($dir+"/builtin.mlp.cpu.json"),
  "modeldev-mlp-gpu":($dir+"/builtin.mlp.gpu.json"),
  "modeldev-sft-lora-cpu":($dir+"/builtin.sft_lora.cpu.json"),
  "modeldev-sft-lora-gpu":($dir+"/builtin.sft_lora.gpu.json")}' > "$ANI_WORK_DIR/material-files.json"
python3 "$ANI_COMPILER_HOME/environment/bundle.py" seal --prepared "$ANI_WORK_DIR/material-reference.json" \
  --materials "$ANI_WORK_DIR/material-files.json" --output "$ANI_WORK_DIR/sealed"
