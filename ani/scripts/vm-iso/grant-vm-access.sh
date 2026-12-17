#!/usr/bin/env bash
# 为当前已有租户补 Resource 的 VM 权限，不修改 Installer、服务配置或数据库。
# 规则取自 Installer 的 governance-rbac.yaml 和 governance-network-preparation-rbac.yaml。
set -euo pipefail
umask 077
tool_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
if [ "${VM_ISO_CONFIG_LOADED:-}" != 1 ] && [ -f "${ISO_IMPORT_CONFIG:-$tool_dir/site.env}" ]; then
  set -a
  source "${ISO_IMPORT_CONFIG:-$tool_dir/site.env}"
  set +a
fi
resource_ns=${RESOURCE_NS:-ani-system}
resource_deploy=${RESOURCE_DEPLOY:-ani-resource-service}
work_root=${WORK_ROOT:-${HOME}/vm-media-import-runs}
mkdir -p -- "$work_root"
access_dir=$(mktemp -d "$work_root/vm-access-XXXXXXXX")
K=(kubectl --kubeconfig "${KUBE_CONFIG_FILE:-${KUBECONFIG:-${HOME}/.kube/config}}" --request-timeout=60s)
if [ -n "${KUBE_CONTEXT:-}" ]; then K+=(--context "$KUBE_CONTEXT"); fi

resource_sa=$("${K[@]}" -n "$resource_ns" get deployment "$resource_deploy" -o jsonpath='{.spec.template.spec.serviceAccountName}')
resource_sa=${resource_sa:-default}
if [ -n "${TENANT_NAMESPACE:-}" ]; then
  "${K[@]}" get namespace "$TENANT_NAMESPACE" -o json > "$access_dir/namespaces.json"
  jq '[.metadata.name]' "$access_dir/namespaces.json" > "$access_dir/tenants.json"
else
  "${K[@]}" get namespaces -l network.ani.io/managed-by=ani-network-service -o json > "$access_dir/namespaces.json"
  jq '[.items[] | select(.status.phase == "Active" and .metadata.deletionTimestamp == null) | select(.metadata.name == ("tenant-" + (.metadata.labels["ani.io/resource-tenant-id"] // ""))) | .metadata.name] | unique' "$access_dir/namespaces.json" > "$access_dir/tenants.json"
fi

# 独立角色追加原版 VM 所需权限，保留现场已有 Role/Binding。
role_name="${resource_deploy}-vm-access"
cluster_role="${resource_ns}-${role_name}"
jq -n --arg ns "$resource_ns" --arg sa "$resource_sa" --arg role "$role_name" --arg cluster "$cluster_role" --slurpfile tenants "$access_dir/tenants.json" '
  def rolemeta($name): {name: $name};
  def subject: [{kind: "ServiceAccount", name: $sa, namespace: $ns}];
  def ref($kind; $name): {apiGroup: "rbac.authorization.k8s.io", kind: $kind, name: $name};
  {
    apiVersion: "v1", kind: "List", items: ([
      {
        apiVersion: "rbac.authorization.k8s.io/v1", kind: "ClusterRole", metadata: rolemeta($cluster),
        rules: [
          {apiGroups: [""], resources: ["namespaces"], verbs: ["get", "create"]},
          {apiGroups: [""], resources: ["persistentvolumes"], verbs: ["get"]},
          {apiGroups: ["networking.kubercloud.com"], resources: ["basicnetworkisolations"], verbs: ["get", "create", "patch", "update"]},
          {apiGroups: ["k8s.cni.cncf.io"], resources: ["network-attachment-definitions"], verbs: ["get", "create"]},
          {apiGroups: [""], resources: ["serviceaccounts"], verbs: ["get", "create"]},
          {apiGroups: ["kubevirt.io"], resources: ["virtualmachines", "virtualmachineinstances"], verbs: ["list", "watch"]},
          {apiGroups: [""], resources: ["pods"], verbs: ["list", "watch"]},
          {apiGroups: ["kubevirt.io"], resources: ["kubevirts"], verbs: ["list"]},
          {apiGroups: ["storage.k8s.io"], resources: ["storageclasses"], verbs: ["get", "list"]},
          {apiGroups: ["snapshot.storage.k8s.io"], resources: ["volumesnapshotclasses", "volumesnapshotcontents"], verbs: ["get", "list"]},
          {apiGroups: ["cdi.kubevirt.io"], resources: ["storageprofiles"], verbs: ["get", "list"]}
        ]
      },
      {
        apiVersion: "rbac.authorization.k8s.io/v1", kind: "ClusterRoleBinding", metadata: rolemeta($cluster),
        roleRef: ref("ClusterRole"; $cluster), subjects: subject
      }
    ] + [
      $tenants[0][] as $tenant | [
        {
          apiVersion: "rbac.authorization.k8s.io/v1", kind: "Role", metadata: {name: $role, namespace: $tenant},
          rules: [
            {apiGroups: [""], resources: ["persistentvolumeclaims"], verbs: ["get", "list", "create", "update", "patch", "delete"]},
            {apiGroups: [""], resources: ["pods", "events", "serviceaccounts"], verbs: ["get", "list", "create"]},
            {apiGroups: [""], resources: ["pods/log"], verbs: ["get"]},
            {apiGroups: [""], resources: ["secrets"], verbs: ["get", "create", "delete"]},
            {apiGroups: ["k8s.cni.cncf.io"], resources: ["network-attachment-definitions"], verbs: ["get", "create"]},
            {apiGroups: ["kubevirt.io"], resources: ["virtualmachines", "virtualmachineinstances"], verbs: ["get", "list", "create", "update", "patch", "delete"]},
            {apiGroups: ["subresources.kubevirt.io"], resources: ["virtualmachines/start", "virtualmachines/stop", "virtualmachines/restart", "virtualmachineinstances/console", "virtualmachineinstances/vnc", "virtualmachineinstances/guestosinfo", "virtualmachineinstances/filesystemlist"], verbs: ["get", "update"]},
            {apiGroups: ["cdi.kubevirt.io"], resources: ["datavolumes"], verbs: ["get", "list", "create", "update", "patch", "delete"]},
            {apiGroups: ["upload.cdi.kubevirt.io"], resources: ["uploadtokenrequests"], verbs: ["get", "create", "delete"]},
            {apiGroups: ["snapshot.kubevirt.io"], resources: ["virtualmachinesnapshots", "virtualmachinesnapshotcontents", "virtualmachinerestores"], verbs: ["get", "list", "create", "update", "patch", "delete"]},
            {apiGroups: ["snapshot.storage.k8s.io"], resources: ["volumesnapshots"], verbs: ["get", "list", "create", "delete"]},
            {apiGroups: ["scheduling.volcano.sh"], resources: ["podgroups"], verbs: ["get"]}
          ]
        },
        {
          apiVersion: "rbac.authorization.k8s.io/v1", kind: "RoleBinding", metadata: {name: $role, namespace: $tenant},
          roleRef: ref("Role"; $role), subjects: subject
        }
      ][]
    ])
  }
' > "$access_dir/vm-rbac.json"
"${K[@]}" apply -f "$access_dir/vm-rbac.json"
printf 'Resource VM 授权身份：%s/%s\n' "$resource_ns" "$resource_sa"
if jq -e 'length > 0' "$access_dir/tenants.json" >/dev/null; then
  printf '已授权租户：\n'
  jq -r '.[]' "$access_dir/tenants.json"
else
  printf '当前没有已创建的租户命名空间。租户创建后运行 bash grant-vm-access.sh 即可补 VM 权限。\n'
fi
printf '实际授权清单：%s/vm-rbac.json\n' "$access_dir"
