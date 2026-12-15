#!/usr/bin/env bash
# Assemble platform settings from the deployed services and compiled workspace profile.
set -euo pipefail
source "${1:?parameters.sh}"
source "$ANI_COMMON_WORK_DIR/common.sh"
temporary=$(mktemp -d "$ANI_WORK_DIR/platform-input.XXXXXXXX")
cleanup() { rm -f "$temporary"/{kfp-ca,storage-ca,modeldev-ca,metadata.json}; rmdir "$temporary" 2>/dev/null || true; }
trap cleanup EXIT
"${KUBE[@]}" -n kubeflow get configmap ani-kfp-ca -o json | jq -r '.data["ca.crt"]' > "$temporary/kfp-ca"
"${KUBE[@]}" -n "$ANI_RUSTFS_NAMESPACE" get configmap "$ANI_RUSTFS_CA" -o json | jq -r '.data["ca.crt"]' > "$temporary/storage-ca"
"${KUBE[@]}" -n "$ANI_NAMESPACE" get secret ani-modeldev-server-tls -o json | jq -r '.data["ca.crt"]' | base64 -d > "$temporary/modeldev-ca"
"${KUBE[@]}" -n kubeflow get configmap metadata-grpc-configmap -o json > "$temporary/metadata.json"
revision=$(sha256sum "$ANI_WORK_DIR/sealed/manifest.json" | cut -d' ' -f1)
endpoint="https://$ANI_RUSTFS_SERVICE.$ANI_RUSTFS_NAMESPACE.svc.cluster.local:9000"
jq -n --arg cluster "$ANI_CLUSTER_ID" --arg endpoint "$endpoint" --arg revision "$revision" \
  --rawfile kfp_ca "$temporary/kfp-ca" --rawfile s3_ca "$temporary/storage-ca" --rawfile modeldev_ca "$temporary/modeldev-ca" \
  --slurpfile meta "$temporary/metadata.json" --slurpfile native "$ANI_WORK_DIR/native-policy-input.json" \
  --slurpfile storage "$ANI_WORK_DIR/business-storage.json" --slurpfile artifact "$ANI_WORK_DIR/artifact-storage.json" \
  --slurpfile baseline "$ANI_WORK_DIR/compile/modeldev-mlp-cpu.json" --slurpfile build "$ANI_WORK_DIR/build.json" '
  $storage[0] as $s | ($native[0].principals.kfp_api | split(":")) as $api |
  {cluster_id:$cluster,kfp_connection_ref:"modeldev-kfp",kfp_endpoint:"https://ani-kfp-entry.kubeflow.svc.cluster.local:8443",
   kfp_token_file:"/var/run/modeldev-kfp/token",kfp_ca_file:"/etc/modeldev/ca/kfp/ca.crt",
   experiment_uniqueness_verified:false,experiment_uniqueness_evidence_sha256:"",
   artifact_endpoint:$endpoint,artifact_region:"us-east-1",artifact_bucket:$artifact[0].bucket,
   artifact_access_key_file:"/var/run/modeldev-kfp-artifact-credentials/access_key",
   artifact_secret_key_file:"/var/run/modeldev-kfp-artifact-credentials/secret_key",
   artifact_bucket_isolation_evidence_sha256:$artifact[0].isolation_evidence_sha256,
   kfp_ca_key:$native[0].kfp_ca_key,kfp_public_ca:$kfp_ca,
   metadata_host:($meta[0].data.METADATA_GRPC_SERVICE_HOST + ".kubeflow.svc.cluster.local"),
   metadata_port:$meta[0].data.METADATA_GRPC_SERVICE_PORT,
   step_owner:{token_file:"/var/run/secrets/kubernetes.io/serviceaccount/token",grpc_target:"ani-modeldev.ani-system.svc.cluster.local:19092",
     grpc_server_name:"ani-modeldev-service",grpc_ca_file:"/etc/modeldev-step/modeldev-ca.pem",workspace_directory:"/workspace",
     inventory_file:"/workspace/publication/collected-output.json",poll_interval_seconds:2,timeout_seconds:14400,
     s3:{endpoint:$endpoint,region:"us-east-1",ca_file:"/etc/modeldev-step/s3-ca.pem",streaming_timeout_seconds:14400}},
   modeldev_public_ca:$modeldev_ca,s3_public_ca:$s3_ca,
   input_scope:{storage_connection_id:$s.connection_id,bucket:$s.input_bucket,approved_prefix:"",credential_reference:$s.credential_reference},
   publication_scope:{storage_connection_id:$s.connection_id,bucket:$s.publication_bucket,approved_prefix:"",credential_reference:$s.credential_reference},
   model_scope:{storage_connection_id:$s.connection_id,bucket:$s.model_bucket,approved_prefix:"",credential_reference:$s.credential_reference},
   workspace:{mode:"EXECUTION_PVC",storage_class:$baseline[0].storage_class,access_mode:$baseline[0].workspace_access_mode,capacity_bytes:"68719476736",
     input_subpath:"inputs",training_subpath:"training",reports_subpath:"reports",publication_subpath:"publication",work_subpath:"work"},
   timing:{execution_timeout_default_seconds:10800,execution_timeout_max_seconds:14400,step_timeout_seconds:14400},
   input_file_path:"/inputs/dataset-manifest.json",output_directory_path:"/workspace/training",target_platform:{os:"linux",architecture:"amd64"},
   dispatch_owner:{reference:"ani-modeldev-service",revision_sha256:$revision,pipeline_root:""},
   controller_principals:($native[0].principals | [.kfp_api,.argo,.trainer,.jobset,.job_controller] | unique | sort),
   kfp_api_service_account:{kind:"ServiceAccount",namespace:$api[2],name:$api[3]},anonymous_images:$build[0].anonymous_images}
' > "$ANI_WORK_DIR/platform-template.json"
