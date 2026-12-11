#!/usr/bin/env bash
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
cd "$root"
sha=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa

for chart in ani/charts/ani-*; do
  [ -f "$chart/Chart.yaml" ] || continue
  [ -f "$chart/.helmignore" ]
  [ -f "$chart/values.schema.json" ]
  name=${chart##*/}
  namespace=ani-system
  args=()
  case "$name" in
    ani-kfp|ani-kfp-entry) namespace=kubeflow ;;
    ani-inference)
      args+=(--set-string inferenceRuntime.clusterID=00000000-0000-0000-0000-000000000001
        --set-string inferenceRuntime.namespaceUID=00000000-0000-0000-0000-000000000002
        --set-string imageRegistry.grpcAddress=ani-resource-grpc.ani-system.svc:19094
        --set-string imageRegistry.targetOS=linux --set-string imageRegistry.targetArchitecture=amd64) ;;
    ani-modeldev)
      args+=(--set-string "configMap=example-config,configSHA256=$sha,materials.configMap=example-materials,materials.sha256=$sha,platform.configMap=example-platform,platform.sha256=$sha"
        --set-string "clusterID=00000000-0000-0000-0000-000000000001,storage.buckets.publication=publication,storage.buckets.model=model,storage.buckets.artifact=artifact,storage.buckets.input=input,storage.artifactIsolationEvidenceSHA256=$sha"
        --set-string 'registry.authority=registry.example.test,registry.project=ani,training.cpu.imageID=img_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa,training.gpu.imageID=img_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb'
        --set-string 'kfp.driverImage=example/driver:v1,kfp.launcherImage=example/launcher:v1,kfp.argoexecImage=example/argo:v1') ;;
    ani-modeldev-webhook)
      args+=(--set-string "image=example/webhook:v1,configMap=example-config,configSHA256=$sha,materials.configMap=example-materials,materials.sha256=$sha,network.kubernetesServiceCIDR=10.0.0.1/32"
        --set 'network.apiServerCIDRs={10.0.0.1/32},network.apiServerPort=6443,network.kubernetesServicePort=443,platformPrincipals={system:serviceaccount:ani-system:example}') ;;
  esac
  helm lint --strict "$chart" --namespace "$namespace" --kube-version 1.35.11 "${args[@]}"
  helm template "$name" "$chart" --namespace "$namespace" --kube-version 1.35.11 "${args[@]}" >/dev/null
done

ani/hack/sync-common-templates.sh --check
shellcheck ani/hack/*.sh \
  ani/charts/ani-*/database/*.sh \
  ani/charts/ani-s3-bootstrap/files/configure.sh \
  ani/charts/ani-s3-bootstrap/files/configure-milvus.sh \
  ani/charts/ani-fluent-bit/files/configure-opensearch-ingestion.sh \
  ani/charts/ani-observability/files/configure-logs.sh
