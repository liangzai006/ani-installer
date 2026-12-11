#!/usr/bin/env bash
# Assemble the 1.6.0 service configuration from the installed platform inputs.
set -euo pipefail
source "${1:?parameters.sh}"
source "$ANI_COMMON_WORK_DIR/common.sh"
temporary=$(mktemp -d "$ANI_WORK_DIR/service-input.XXXXXXXX")
cleanup() { rm -f "$temporary/ca.json"; rmdir "$temporary" 2>/dev/null || true; }
trap cleanup EXIT
for pair in "kubeflow:ani-kfp-ca:ani-modeldev-kfp-ca" "$ANI_RUSTFS_NAMESPACE:$ANI_RUSTFS_CA:ani-modeldev-storage-ca"; do
  source_namespace=${pair%%:*}; rest=${pair#*:}; source_name=${rest%%:*}; target_name=${rest#*:}
  "${KUBE[@]}" -n "$source_namespace" get configmap "$source_name" -o json |
    jq --arg ns "$ANI_NAMESPACE" --arg name "$target_name" \
      '{apiVersion:"v1",kind:"ConfigMap",metadata:{namespace:$ns,name:$name},data:.data}' > "$temporary/ca.json"
  "${KUBE[@]}" apply -f "$temporary/ca.json"
done
platform="$ANI_WORK_DIR/platform-template.json"
jq -n --argjson max "$ANI_MAX_CONTENT_BYTES" --arg model_s3 "$ANI_MODEL_S3_ENDPOINT" \
  --argjson dataset "${ANI_DATASET_IMPORT_CONFIG:-null}" --slurpfile images "$ANI_WORK_DIR/image-references.json" \
  --slurpfile platform "$platform" '
  $platform[0] as $p |
  {server:{grpc:{network:"tcp",addr:"0.0.0.0:19090",timeout:"30s"},admin:{network:"tcp",addr:"0.0.0.0:19091",timeout:"1s"},shutdown_timeout:"10s"},
   command:{database_url_file:"/etc/modeldev/database/dsn",client_ca_file:"/etc/modeldev/tls/server/ca.crt",
     certificate_file:"/etc/modeldev/tls/server/tls.crt",private_key_file:"/etc/modeldev/tls/server/tls.key",governance_dns_name:"ani-governance",
     admission_resolution:{catalogue_directory:"/etc/modeldev-materials"},
     model:{endpoint:"ani-model-grpc.ani-system.svc.cluster.local:19090",ca_file:"/etc/modeldev/tls/model/ca.crt",
       client_dns_name:"ani-modeldev-service",certificate_file:"/etc/modeldev/tls/client/tls.crt",private_key_file:"/etc/modeldev/tls/client/tls.key",
       server_name:"ani-model.ani.internal",actor:"modeldev:service",timeout:"30s",
       base_model_storage_scope:{connection_id:$p.model_scope.storage_connection_id,bucket:$p.model_scope.bucket,credential_reference:$p.model_scope.credential_reference}}},
   runtime:{limits:{max_content_bytes:$max},import_timeout_seconds:1800,model_resolution_timeout_seconds:300,
     upload_close:{legacy_max_ttl_seconds:43200,max_request_duration_seconds:0,max_request_duration_verified:false},
     step:{network:"tcp",addr:"0.0.0.0:19092",timeout:"30s"},
     certificate_file:"/etc/modeldev/tls/step/tls.crt",private_key_file:"/etc/modeldev/tls/step/tls.key",
     kubernetes:{endpoint:"https://kubernetes.default.svc",ca_file:"/var/run/secrets/kubernetes.io/serviceaccount/ca.crt",token_file:"/var/run/secrets/kubernetes.io/serviceaccount/token"},
     pipeline:{endpoint:$p.kfp_endpoint,ca_file:$p.kfp_ca_file,token_file:$p.kfp_token_file},
     object_storage:{endpoint:$model_s3,ca_file:"/etc/modeldev/ca/storage/ca.crt",region:$p.artifact_region,
       credentials_file:"/etc/modeldev/storage/credentials.json",connection_id:$p.publication_scope.storage_connection_id},
     token_audience:"https://kubernetes.default.svc.cluster.local",api_timeout:"30s",dispatch_interval:"1s"},
   image_runtime:{endpoint:"ani-resource-grpc.ani-system.svc.cluster.local:19094",ca_file:"/etc/modeldev/tls/resource/ca.crt",
     certificate_file:"/etc/modeldev/tls/client/tls.crt",private_key_file:"/etc/modeldev/tls/client/tls.key",server_name:"ani-network-service",timeout:"5s"}}
  | if $dataset.enabled then .runtime.dataset_import = {
      huggingface_endpoint:$dataset.huggingfaceEndpoint,modelscope_endpoint:$dataset.modelscopeEndpoint,
      importer_image:$images[0].importer,importer_image_digest:($images[0].importer | split("@sha256:")[1]),
      importer_service_account:"modeldev-dataset-importer",storage_class:$dataset.storageClass,
      cpu_request:$dataset.resources.requests.cpu,cpu_limit:$dataset.resources.limits.cpu,
      memory_request:$dataset.resources.requests.memory,memory_limit:$dataset.resources.limits.memory,
      pvc_size:$dataset.size,max_running_imports:$dataset.maxRunningImports,
      credential_file:"/var/run/modeldev-import-credentials/credentials.json"} else . end
' > "$ANI_WORK_DIR/runtime-config.json"
jq -n --slurpfile images "$ANI_WORK_DIR/image-references.json" --slurpfile bundle "$ANI_WORK_DIR/sealed/manifest.json" '
  {images:{service:$images[0].service,webhook:$bundle[0].support_images.material_copy}}
' > "$ANI_WORK_DIR/service-references.json"
