#!/usr/bin/env bash
# Prepare the GPU provider and apply it to an existing ANI Accelerator release.
# Run separately after the cluster and Accelerator service have been installed.
set -euo pipefail

if [[ $# -lt 2 || $# -gt 3 ]]; then
  echo "Usage: $0 <acc-bootstrap binary> <gpu-node1,gpu-node2> [kubeconfig]" >&2
  exit 1
fi

bootstrap=$1
nodes=$2
kubeconfig=${3:-/etc/kubernetes/admin.conf}
script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
chart="$script_dir/../charts/ani-accelerator"
work_dir=${GPU_WORK_DIR:-/etc/kubernetes/ani/accelerator-gpu}
connection_ref=${GPU_CONNECTION_REF:-local-kubernetes}
runtime_class=${GPU_RUNTIME_CLASS:-nvidia}
queue=${GPU_QUEUE:-default}

mkdir -p "$work_dir/bundles"
bundle=$(mktemp -d "$work_dir/bundles/work.XXXXXXXXXX")/bundle
context=$(kubectl --kubeconfig "$kubeconfig" config current-context)
"$bootstrap" prepare --kubeconfig "$kubeconfig" --context "$context" \
  --connection-ref "$connection_ref" --api-server https://kubernetes.default.svc \
  --server-name kubernetes.default.svc --ca-file /var/run/ani/kubernetes/ca.crt \
  --token-file /var/run/ani/kubernetes/token --hami-core-revision 3d2f7f107bbce4dd422c9b2d3d37d439cfdfd21c \
  --device-plugin-version v1.13.0 --volcano-version v1.15.2 \
  --plugin-namespace kube-system --plugin-selector name=volcano-device-plugin \
  --plugin-container volcano-device-plugin --plugin-config-map volcano-vgpu-node-config \
  --scheduler-namespace volcano-system --scheduler-selector app=volcano-scheduler \
  --scheduler-container ani-volcano-scheduler --scheduler-config-map ani-volcano-scheduler-configmap \
  --runtime-class "$runtime_class" --queue "$queue" --nodes "$nodes" --output-dir "$bundle"

printf '%s\n' "$bundle" > "$work_dir/latest-bundle.path"
jq '{provider: {kubernetesIdentity: true, connections: .connections}}' \
  "$bundle/provider.json" > "$bundle/provider-values.json"
helm --kubeconfig "$kubeconfig" upgrade ani-accelerator "$chart" --namespace ani-system \
  --reuse-values --values "$bundle/provider-values.json" --no-hooks --wait --timeout 5m
printf 'GPU provider: %s\n' "$bundle/provider-values.json"
