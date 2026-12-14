#!/usr/bin/env bash
set -euo pipefail
modeldev=$(cd -- "$(dirname -- "$0")/.." && pwd)
image=${1:?specify the compiler image repository and tag}
source_dir=$(cd -- "${2:?specify the matching ModelDev source directory}" && pwd)
context=$(mktemp -d)
trap 'rm -r -- "$context"' EXIT

tar -xzf "$modeldev/compiler/kfp-python-2.16.0-amd64.tar.gz" -C "$context" fedora-rootfs.tar py313/
(cd "$source_dir" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 sh scripts/with-cnb.sh go build -mod=readonly -trimpath -o "$context/modeldev-execution-materials" ./scripts/modeldev-execution-materials)
mkdir -p "$context/material-sources/training/finetuning"
cp "$source_dir/training/train_mlp.py" "$context/material-sources/training/"
cp "$source_dir/training/finetuning/"{configuration.py,finetune_entry.py} "$context/material-sources/training/finetuning/"
mkdir "$context/environment" "$context/pipelines"
cp "$modeldev/environment/"{bundle.py,publisher.py,compile-materials.sh,prepare-build-inputs.sh,seal-materials.sh} "$context/environment/"
cp "$modeldev/pipelines/"{cpu_p01.py,reference-configs.json} "$context/pipelines/"
docker build --platform linux/amd64 -f "$modeldev/compiler/Dockerfile" -t "$image" "$context"
