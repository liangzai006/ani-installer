#!/usr/bin/env bash
# Assemble the webhook configuration from installed cluster and bundle data.
set -euo pipefail
source "${1:?parameters.sh}"
source "$ANI_COMMON_WORK_DIR/common.sh"
temporary=$(mktemp -d "$ANI_WORK_DIR/webhook-config.XXXXXXXX")
cleanup() { rm -f "$temporary"/{config.json,map.json,endpoints.json,service.json}; rmdir "$temporary" 2>/dev/null || true; }
trap cleanup EXIT
"${KUBE[@]}" -n default get endpoints kubernetes -o json > "$temporary/endpoints.json"
"${KUBE[@]}" -n default get service kubernetes -o json > "$temporary/service.json"
bundle="$ANI_WORK_DIR/sealed/manifest.json"
digest=$(sha256sum "$bundle" | cut -d' ' -f1)
jq --arg cluster "$ANI_CLUSTER_ID" --arg digest "$digest" \
  --slurpfile p "$ANI_WORK_DIR/native-policy-input.json" \
  --slurpfile images "$ANI_WORK_DIR/image-references.json" '
  {schema_version:"ani.modeldev.webhook.v2", cluster_id:$cluster,
   material_bundle_file:"/etc/modeldev-materials/manifest.json", material_bundle_digest:$digest,
   importer_image:$images[0].importer,
   argo_creator:$p[0].principals.argo,
   training:{service_account:"trainer-workload",creator:$p[0].principals.job_controller},
   driver:{image:.support_images.driver,command:["driver"],allowed_support_images:[$images[0].argoexec]},
   controller_principals:($p[0].principals | [.kfp_api,.argo,.trainer,.jobset,.job_controller] | unique | sort),
   profiles:[.profiles[] | {id,kind:(if .implementation_id=="builtin.mlp" then "GENERAL_TRAINING" else "FINETUNING" end),
     material_file,material_sha256,component_image,allowed_support_images:[$images[0].argoexec,$images[0].launcher],
     run_as_user:10001,run_as_group:10001,fs_group:10001}]}
' "$bundle" > "$temporary/config.json"
config_digest=$(sha256sum "$temporary/config.json" | cut -d' ' -f1)
config_name="ani-modeldev-webhook-${config_digest:0:12}"
jq -nc --arg name "$config_name" --arg namespace "$ANI_NAMESPACE" --rawfile config "$temporary/config.json" \
  '{apiVersion:"v1",kind:"ConfigMap",metadata:{name:$name,namespace:$namespace},immutable:true,data:{"config.json":$config}}' > "$temporary/map.json"
"${KUBE[@]}" apply -f "$temporary/map.json"
jq -n --arg image "$(jq -r '.support_images.material_copy' "$bundle")" \
  --arg config "$config_name" --arg config_digest "$config_digest" \
  --slurpfile materials "$ANI_WORK_DIR/materials-reference.json" \
  --slurpfile policy "$ANI_WORK_DIR/native-policy-input.json" \
  --slurpfile endpoints "$temporary/endpoints.json" --slurpfile service "$temporary/service.json" '
  def cidr: . + (if contains(":") then "/128" else "/32" end);
  {image:$image,configMap:$config,configSHA256:$config_digest,materials:$materials[0],
   network:{apiServerCIDRs:([$endpoints[0].subsets[].addresses[].ip | cidr] | unique | sort),
     kubernetesServiceCIDR:($service[0].spec.clusterIP | cidr),
     apiServerPort:$endpoints[0].subsets[0].ports[0].port,kubernetesServicePort:$service[0].spec.ports[0].port},
   platformPrincipals:($policy[0] | (.node_principals + [.network_metadata_writer,.network_status_writer,
     .gc_finalizer_writer.username,.scheduler_writer.username,.device_plugin_writer.username,
     .principals.trainer,.principals.jobset] | unique | sort))}
' > "$ANI_WORK_DIR/webhook-install.json"
