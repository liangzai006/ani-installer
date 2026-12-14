#!/usr/bin/env bash
# Bind the four profiles to this installation's images and workspace.
set -euo pipefail
mkdir -p "$ANI_WORK_DIR/compile" "$ANI_WORK_DIR/material-facts"
source_dir="$ANI_COMPILER_HOME/training"
general_entry=$(sha256sum "$source_dir/train_mlp.py" | cut -d' ' -f1)
finetuning_entry=$(sha256sum "$source_dir/finetuning/finetune_entry.py" | cut -d' ' -f1)
mapping=$(sha256sum "$source_dir/finetuning/configuration.py" | cut -d' ' -f1)
baseline="$ANI_COMPILER_HOME/pipelines/reference-configs.json"
images="$ANI_WORK_DIR/image-references.json"
mirrors="$ANI_WORK_DIR/mirrored-images.json"
for profile in modeldev-mlp-cpu modeldev-mlp-gpu modeldev-sft-lora-cpu modeldev-sft-lora-gpu; do
  device=${profile##*-}
  if [[ $profile == modeldev-mlp-* ]]; then
    implementation=builtin.mlp; kind=GENERAL_TRAINING; entry=$general_entry; key="training_$device"
    component=$(jq -r '.step' "$images")
  else
    implementation=builtin.sft_lora; kind=FINETUNING; entry=$finetuning_entry; key="training_$device"
    component=$(jq -r --arg key "$key" '.[$key].reference' "$mirrors")
  fi
  jq -n --arg profile "$profile" --arg kind "$kind" --arg component "$component" --arg storage "${ANI_WORKSPACE_STORAGE_CLASS:-ani-cephfs}" \
    --arg access "${ANI_WORKSPACE_ACCESS_MODE:-}" --slurpfile baseline "$baseline" '
    $baseline[0][$profile] + {storage_class:$storage,admission_profile:$profile,kind:$kind,component_image:$component,owner_config_map:"modeldev-step-owner"}
    | if $access == "" then . else .workspace_access_mode = $access end
  ' > "$ANI_WORK_DIR/compile/$profile.json"
  jq -n --arg profile "$profile" --arg implementation "$implementation" --arg device "$device" --arg entry "$entry" --arg mapping "$mapping" \
    --slurpfile baseline "$ANI_WORK_DIR/compile/$profile.json" --slurpfile registration "$ANI_WORK_DIR/image-registrations/$key.json" \
    --slurpfile capability "$ANI_WORK_DIR/runtime-capabilities/$device.json" '
    ($registration[0] | {image_id:.ID,image_version:(.Version|tostring),image_scope:"platform",digest:.ResolvedReference,entry_sha256:$entry,python_executable:$capability[0].python_executable}) as $image |
    {schema_version:"ani.modeldev.material-input.v3",implementation_id:$implementation,device_mode:$device,
     training_image:$image,pipeline:{},workspace_storage_class:$baseline[0].storage_class,workspace_access_mode:$baseline[0].workspace_access_mode,
     workspace_capacity_bytes:68719476736,component_resources:$baseline[0].component_resources} +
     (if $implementation=="builtin.sft_lora" then {finetuning:{export_image:$image,verify_image:$image,mapping_sha256:$mapping,
       runtime_capabilities:$capability[0].capabilities,model_template_associations:[]}} else {} end)
  ' > "$ANI_WORK_DIR/material-facts/$profile.json"
done
jq -n --arg registry "$ANI_HARBOR_ADDRESS" --arg project "$ANI_HARBOR_PROJECT" --arg source_commit "$ANI_MODELDEV_SOURCE_COMMIT" --arg source_tree "$ANI_MODELDEV_SOURCE_TREE" --arg root "$ANI_WORK_DIR/compile" \
  --slurpfile images "$images" --slurpfile mirrors "$mirrors" '
  {source_commit:$source_commit,source_tree:$source_tree,
   registry_authority:$registry,platform_project:$project,
   anonymous_images:[],
   support_images:{driver:$images[0].driver,launcher:$images[0].launcher,material_copy:$images[0].webhook},
   profiles:(["modeldev-mlp-cpu","modeldev-mlp-gpu","modeldev-sft-lora-cpu","modeldev-sft-lora-gpu"] | map({id:.,compile_config:($root+"/"+.+".json")}))}
' > "$ANI_WORK_DIR/build.json"
