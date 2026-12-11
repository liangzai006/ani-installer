#!/usr/bin/env bash
set -euo pipefail
source "${1:?parameters.sh}"
python=${2:-python3}
root="$ANI_WORK_DIR/material-fedora"
tools="$ANI_WORK_DIR/kfp-wheels"
mkdir -p "$root" "$ANI_WORK_DIR/materials"
if [[ ! -f $root/etc/fedora-release ]]; then
  tar -xf "$tools/fedora-rootfs.tar" -C "$root"
fi
mkdir -p "$root/modeldev/input" "$root/modeldev/output" "$root/modeldev/source"
cp "$tools/modeldev-execution-materials" "$root/modeldev/renderer"
cp -R "$tools/material-sources/training" "$root/modeldev/source/"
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
    modeldev-mlp-*) implementation=builtin.mlp; entry=/modeldev/source/training/train_mlp.py ;;
    modeldev-sft-lora-*) implementation=builtin.sft_lora; entry=/modeldev/source/training/finetuning/finetune_entry.py ;;
  esac
  device=${profile##*-}
  name="$implementation.$device.json"
  jq -c --arg profile "$profile" --slurpfile reference "$ANI_WORK_DIR/material-reference.json" '
    ($reference[0].profiles[] | select(.id == $profile)) as $profile |
    .pipeline = {phase:$profile.phase,pipeline_id:$profile.pipeline_id,
      pipeline_version_id:$profile.version_id,pipeline_ir_sha256:$profile.ir_sha256}
  ' "$ANI_WORK_DIR/material-facts/$profile.json" > "$root/modeldev/input/$profile.json"
  rm -f -- "$root/modeldev/output/$name"
  chroot "$root" /modeldev/renderer --facts "/modeldev/input/$profile.json" \
    --entry "$entry" --mapping /modeldev/source/training/finetuning/configuration.py \
    --output "/modeldev/output/$name"
  cp "$root/modeldev/output/$name" "$ANI_WORK_DIR/materials/$name"
done
jq -nc --arg dir "$ANI_WORK_DIR/materials" '{
  "modeldev-mlp-cpu":($dir+"/builtin.mlp.cpu.json"),
  "modeldev-mlp-gpu":($dir+"/builtin.mlp.gpu.json"),
  "modeldev-sft-lora-cpu":($dir+"/builtin.sft_lora.cpu.json"),
  "modeldev-sft-lora-gpu":($dir+"/builtin.sft_lora.gpu.json")}' > "$ANI_WORK_DIR/material-files.json"
"$python" "$ANI_WORK_DIR/environment/bundle.py" seal --prepared "$ANI_WORK_DIR/material-reference.json" \
  --materials "$ANI_WORK_DIR/material-files.json" --output "$ANI_WORK_DIR/sealed"
