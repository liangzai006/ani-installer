#!/usr/bin/env bash
set -euo pipefail
export ANI_WORK_DIR=/work ANI_COMPILER_HOME=/opt/modeldev
cp -rL /input/* "$ANI_WORK_DIR/"
cd "$ANI_WORK_DIR"

bash "$ANI_COMPILER_HOME/environment/prepare-build-inputs.sh"
python3 "$ANI_COMPILER_HOME/environment/bundle.py" compile \
  --config build.json --compiler "$ANI_COMPILER_HOME/pipelines/cpu_p01.py" --output prepared
bash "$ANI_COMPILER_HOME/environment/seal-materials.sh"

# Only the fixed public material files are returned to KK.
python3 - <<'PY'
import json
from pathlib import Path

files = [Path("build.json"), Path("compile/modeldev-mlp-cpu.json")]
files.extend(p for p in Path("sealed").rglob("*") if p.is_file())
print("KK_MODELDEV_COMPILER_RESULT=" + json.dumps({str(p): p.read_bytes().decode("utf-8") for p in files}, separators=(",", ":")))
PY
