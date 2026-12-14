#!/usr/bin/env bash
# 仅维护旧安装包：适用于使用 ani-instance-workload 与旧 Gov 实例开关的版本。
# 当前版本由 Resource 创建 workload 及租户权限。LEGACY 租户的处理见业务仓 deploy/rbac/instance/README.md。
# https://cnb.cool/ani-stack/ani-resource-service/-/blob/194ef89cc6f88c98dd3d942032d0446dde44a69e/deploy/rbac/instance/README.md
# 旧版用法：bash repair-instance-access.sh tenant-<租户UUID> [...]
set -euo pipefail
set +x
umask 077

if (($# == 0)); then
  printf '用法：bash %s tenant-<租户UUID> [其他租户命名空间...]\n' "$0" >&2
  exit 1
fi

service_namespace=${ANI_SERVICE_NAMESPACE:-ani-system}
resource_deployment=${ANI_RESOURCE_DEPLOYMENT:-ani-resource-service}
gov_deployment=${ANI_GOV_DEPLOYMENT:-ani-governance}
gov_container=${ANI_GOV_CONTAINER:-governance}
workload_account=${ANI_INSTANCE_WORKLOAD_ACCOUNT:-ani-instance-workload}
role_name=ani-resource-instance-access
backup_dir=${INSTANCE_REPAIR_BACKUP_DIR:-$HOME/ani-instance-repair-$(date +%Y%m%d-%H%M%S)-$$}
mkdir -p "$backup_dir"
chmod 700 "$backup_dir"

kubectl -n "$service_namespace" get deployment "$resource_deployment" -o yaml > "$backup_dir/resource-deployment.yaml"
kubectl -n "$service_namespace" get deployment "$gov_deployment" -o yaml > "$backup_dir/governance-deployment.yaml"
resource_account=$(kubectl -n "$service_namespace" get deployment "$resource_deployment" -o jsonpath='{.spec.template.spec.serviceAccountName}')
resource_account=${resource_account:-default}

# 名称从既有对象读取；不创建租户，不自动扩大到其他命名空间。
tenant_namespaces=()
for tenant in "$@"; do
  tenant=$(kubectl get namespace "$tenant" -o jsonpath='{.metadata.name}')
  tenant_namespaces+=("$tenant")
  kubectl -n "$tenant" get serviceaccount "$workload_account" --ignore-not-found -o yaml > "$backup_dir/$tenant-serviceaccount.yaml"
  kubectl -n "$tenant" get role "$role_name" --ignore-not-found -o yaml > "$backup_dir/$tenant-role.yaml"
  kubectl -n "$tenant" get rolebinding "$role_name" --ignore-not-found -o yaml > "$backup_dir/$tenant-rolebinding.yaml"
done
printf '配置备份：%s\nResource 身份：system:serviceaccount:%s:%s\n' "$backup_dir" "$service_namespace" "$resource_account"

# 使用原 Resource Chart 中与容器实例有关的规则；单独命名，保留已有 VM 等授权。
for tenant in "${tenant_namespaces[@]}"; do
  kubectl apply -f - <<YAML
apiVersion: v1
kind: ServiceAccount
metadata:
  name: $workload_account
  namespace: $tenant
automountServiceAccountToken: false
---
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: $role_name
  namespace: $tenant
rules:
  - apiGroups: [""]
    resources: [persistentvolumeclaims]
    verbs: [get, list, create, update, patch, delete]
  - apiGroups: [""]
    resources: [pods, events, serviceaccounts]
    verbs: [get, list, create]
  - apiGroups: [""]
    resources: [pods]
    verbs: [update, patch]
  - apiGroups: [""]
    resources: [pods/log]
    verbs: [get]
  - apiGroups: [""]
    resources: [secrets]
    verbs: [get, create, update, patch, delete]
  - apiGroups: [apps]
    resources: [statefulsets]
    verbs: [get, list, delete]
  - apiGroups: [kubeflow.org]
    resources: [notebooks]
    verbs: [get, list, create, update, patch, delete]
  - apiGroups: [k8s.cni.cncf.io]
    resources: [network-attachment-definitions]
    verbs: [get, create]
  - apiGroups: [scheduling.volcano.sh]
    resources: [podgroups]
    verbs: [get]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: $role_name
  namespace: $tenant
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: Role
  name: $role_name
subjects:
  - kind: ServiceAccount
    name: $resource_account
    namespace: $service_namespace
YAML
done

kubectl -n "$service_namespace" set env "deployment/$gov_deployment" --containers="$gov_container" \
  ANI_INSTANCE_NEW_INTENTS_ENABLED=true \
  ANI_INSTANCE_RESTART_ENABLED=true \
  ANI_INSTANCE_PVC_MUTATIONS_ENABLED=true
kubectl -n "$service_namespace" rollout status "deployment/$gov_deployment" --timeout=300s

printf '已补齐 Gov 容器操作配置，以及以下租户的运行账号和 Resource 权限：\n'
printf '  %s\n' "${tenant_namespaces[@]}"
printf '现在可在 Console 重新提交容器创建。旧失败记录不会被脚本删除或改写。\n'
printf '后续用 Installer 管理时，将这些命名空间加入原 Config 的 spec.ani.resource.governance.tenantNamespaces，并保持 instance.enabled: true；使用已补齐 Gov 配置的新 Installer。\n'
