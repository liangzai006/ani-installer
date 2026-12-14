#!/usr/bin/env bash
# 租户开通后手动执行，只补指定命名空间的 Resource 权限。
set -euo pipefail

tenant=${1:?用法：bash grant-tenant-access.sh tenant-<Resource 租户 UUID>}

grant() {
  local source=$1 role=$2 binding existing
  binding=$(kubectl -n "$tenant" get rolebinding "$source" --ignore-not-found -o json)
  if [[ -z $binding ]]; then
    echo "$tenant 缺少 $source，跳过 $role" >&2
    return
  fi
  existing=$(kubectl -n "$tenant" get rolebinding "$role" --ignore-not-found -o name)
  [[ -z $existing ]] || return 0

  # 沿用 Resource 已开通的账号，原绑定删除时一并回收补充授权。
  jq -e --arg role "$role" '
    select(.metadata.labels["app.kubernetes.io/managed-by"] == "ani-resource-service")
    | {
        apiVersion, kind,
        metadata: {name: $role, namespace: .metadata.namespace,
          ownerReferences: [{apiVersion, kind, name: .metadata.name, uid: .metadata.uid}]},
        roleRef: {apiGroup: "rbac.authorization.k8s.io", kind: "ClusterRole", name: $role},
        subjects
      }
  ' <<<"$binding" | kubectl -n "$tenant" create -f -
}

grant ani-resource-instance ani-storage-tenant
grant ani-resource-vm-image-upload ani-resource-vm-workload
grant ani-resource-vm-image-upload ani-resource-vm-image-source
