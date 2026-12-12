#!/usr/bin/env bash
set -euo pipefail
modeldev=$(cd -- "$(dirname -- "$0")/.." && pwd)
image=${1:?specify the compiler image repository and tag}
context=$(mktemp -d)
trap 'rm -r -- "$context"' EXIT

tar -xzf "$modeldev/compiler/kfp-python-2.16.0-amd64.tar.gz" -C "$context"
mkdir "$context/environment" "$context/pipelines"
cp "$modeldev/environment/"{bundle.py,publisher.py,compile-materials.sh,prepare-build-inputs.sh,seal-materials.sh} "$context/environment/"
cp "$modeldev/pipelines/"{cpu_p01.py,reference-configs.json} "$context/pipelines/"
docker build --platform linux/amd64 -f "$modeldev/compiler/Dockerfile" -t "$image" "$context"
