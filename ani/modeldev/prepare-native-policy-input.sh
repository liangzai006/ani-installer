#!/usr/bin/env bash
set -euo pipefail
source "${1:?parameters.sh}"
source "$ANI_COMMON_WORK_DIR/common.sh"
controller() {
  local namespace=$1 resource=$2 account
  account=$("${KUBE[@]}" -n "$namespace" get "$resource" -o json | jq -r '.spec.template.spec.serviceAccountName // .spec.template.spec.serviceAccount // "default"')
  printf 'system:serviceaccount:%s:%s' "$namespace" "$account"
}
api=$(controller kubeflow deployment/ml-pipeline)
argo=$(controller kubeflow deployment/workflow-controller)
persistence=$(controller kubeflow deployment/ml-pipeline-persistenceagent)
trainer=$(controller kubeflow-system deployment/kubeflow-trainer-controller-manager)
jobset=$(controller kubeflow-system deployment/jobset-controller)
status=$(controller kube-system daemonset/ani-multus)
case "$ANI_NETWORK_STACK" in
  kcn) network=$(controller kcn-system deployment/kcn-controller) ;;
  kubeovn) network=$(controller kube-system deployment/kube-ovn-controller) ;;
esac
maintenance=$("${KUBE[@]}" auth whoami -o json | jq -r '.status.userInfo.username')
nodes=$("${KUBE[@]}" get nodes -o json | jq -c '[.items[].metadata.name | "system:node:" + .] | sort')
jq -nc --arg api "$api" --arg argo "$argo" --arg persistence "$persistence" --arg trainer "$trainer" --arg jobset "$jobset" --arg network "$network" --arg status "$status" --arg maintenance "$maintenance" --argjson nodes "$nodes" '
  {principals:{dataset_control:"system:serviceaccount:ani-system:modeldev-control",control:"system:serviceaccount:ani-system:modeldev-control",webhook:"system:serviceaccount:ani-system:ani-modeldev-webhook",kfp_api:$api,argo:$argo,trainer:$trainer,jobset:$jobset,job_controller:"system:serviceaccount:kube-system:job-controller",persistence_agent:$persistence,maintenance:$maintenance},
   node_principals:$nodes,kfp_ca_key:"ca.crt",network_metadata_writer:$network,network_status_writer:$status,
   gc_finalizer_writer:{username:"system:serviceaccount:kube-system:generic-garbage-collector"},
   scheduler_writer:{username:"system:serviceaccount:volcano-system:ani-volcano-scheduler"},
   device_plugin_writer:{username:"system:serviceaccount:kube-system:volcano-device-plugin"}}' > "$ANI_WORK_DIR/native-policy-input.json"
