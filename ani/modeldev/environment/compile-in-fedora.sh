#!/usr/bin/env bash
set -euo pipefail
source "${1:?parameters.sh}"
root="$ANI_WORK_DIR/material-fedora"
mkdir -p "$root/modeldev/environment" "$root/modeldev/pipelines" "$root/modeldev/input/compile" "$root/modeldev/output"
cp "$ANI_WORK_DIR/environment/"*.py "$root/modeldev/environment/"
cp "$ANI_WORK_DIR/pipelines/cpu_p01.py" "$root/modeldev/pipelines/"
while IFS=$'\t' read -r profile config; do
  cp "$config" "$root/modeldev/input/compile/$profile.json"
done < <(jq -r '.profiles[] | [.id,.compile_config] | @tsv' "$ANI_WORK_DIR/build.json")
jq '.profiles |= map(.compile_config = ("/modeldev/input/compile/" + .id + ".json"))' "$ANI_WORK_DIR/build.json" > "$root/modeldev/input/build.json"
PYTHONPATH=/modeldev/kfp-python chroot "$root" /usr/bin/python3 /modeldev/environment/bundle.py compile \
  --config /modeldev/input/build.json --compiler /modeldev/pipelines/cpu_p01.py --output /modeldev/output/prepared
cp -a "$root/modeldev/output/prepared" "$ANI_WORK_DIR/prepared"
jq --arg root "$ANI_WORK_DIR/prepared/ir/" '.profiles |= map(.ir_file = ($root + .id + ".yaml"))' \
  "$ANI_WORK_DIR/prepared/prepared.json" > "$ANI_WORK_DIR/prepared/prepared.new.json"
mv "$ANI_WORK_DIR/prepared/prepared.new.json" "$ANI_WORK_DIR/prepared/prepared.json"
