#!/usr/bin/env bash
# 在控制节点执行：为指定域名追加经节点出网的 KCN /32 路由。
# 用法：bash allow-modelscope-egress.sh [额外下载域名或现场观测到的 IPv4 ...]
# 同时读取集群 DNS 时，指定已有且带 getent 的 Pod 或 Deployment：
# MODELSCOPE_DNS_NAMESPACE=ani-system MODELSCOPE_DNS_POD=deploy/kb-service bash allow-modelscope-egress.sh
set -euo pipefail

export KUBECONFIG="${KUBECONFIG:-/etc/kubernetes/admin.conf}"
KCN_NAMESPACE="${KCN_NAMESPACE:-kcn-system}"
KCN_CONFIG="${KCN_CONFIG:-kcn-config}"
POD_SUBNET="${POD_SUBNET:-kcn-default}"
BACKUP_ROOT="${BACKUP_ROOT:-$PWD/kcn-modelscope-backups}"
MODELSCOPE_DNS_NAMESPACE="${MODELSCOPE_DNS_NAMESPACE:-ani-system}"
MODELSCOPE_DNS_POD="${MODELSCOPE_DNS_POD:-}"
domains=(www.modelscope.cn modelscope.cn cdn-lfs-cn-1.modelscope.cn cdn-lfs-cn-2.modelscope.cn "$@")

# CDN 可能为节点和 Pod 返回不同的地址，合并两边当前解析到的 IPv4。
resolve_ipv4() {
  getent ahostsv4 "$1" || return
  if [[ -n "$MODELSCOPE_DNS_POD" ]]; then
    kubectl -n "$MODELSCOPE_DNS_NAMESPACE" exec "$MODELSCOPE_DNS_POD" -- getent ahostsv4 "$1"
  fi
}

cidrs=()
for domain in "${domains[@]}"; do
  addresses=$(resolve_ipv4 "$domain" | awk '{print $1 "/32"}' | sort -u) || {
    printf '无法解析域名：%s\n' "$domain" >&2
    exit 1
  }
  if [[ -z "$addresses" ]]; then
    printf '域名没有 IPv4 地址：%s\n' "$domain" >&2
    exit 1
  fi
  printf '%s\n%s\n' "$domain" "$addresses"
  while IFS= read -r cidr; do cidrs+=("$cidr"); done <<< "$addresses"
done

mkdir -p "$BACKUP_ROOT"
backup=$(mktemp -d "$BACKUP_ROOT/$(date +%Y%m%d-%H%M%S).XXXXXX")
kubectl -n "$KCN_NAMESPACE" get configmap "$KCN_CONFIG" -o json > "$backup/kcn-config.json"
kubectl -n "$KCN_NAMESPACE" get subnets.networking.kubercloud.com "$POD_SUBNET" -o json > "$backup/pod-subnet.json"
printf '原配置备份：%s\n' "$backup"

original=$(jq -r '.data.intranetNetworks // ""' "$backup/kcn-config.json")
networks=$original
for cidr in "${cidrs[@]}"; do
  if ! awk -v cidr="$cidr" '$1 == "-" && $2 == cidr { found=1 } END { exit !found }' <<< "$networks"; then
    networks+="${networks:+$'\n'}- $cidr"
  fi
done

reload=false
if [[ "$networks" != "$original" ]]; then
  jq -n --arg networks "$networks"$'\n' \
    '{data:{intranetNetworks:$networks}}' > "$backup/kcn-config.patch.json"
  kubectl -n "$KCN_NAMESPACE" patch configmap "$KCN_CONFIG" --type=merge --patch-file "$backup/kcn-config.patch.json"
  reload=true
fi

# 默认 Pod 子网通过节点 IP 做 SNAT，使公网响应能够返回。
if ! jq -e '.spec.natOutgoing == true' "$backup/pod-subnet.json" >/dev/null; then
  kubectl -n "$KCN_NAMESPACE" patch subnets.networking.kubercloud.com "$POD_SUBNET" \
    --type=merge -p '{"spec":{"natOutgoing":true}}'
fi

# 重新加载配置并重建控制器缓存，避免只更新 ConfigMap、未生成新路由。
if [[ "$reload" == true ]]; then
  kubectl -n "$KCN_NAMESPACE" rollout restart deployment/kcn-controller
  kubectl -n "$KCN_NAMESPACE" rollout status deployment/kcn-controller --timeout=180s
fi

printf 'KCN 配置已更新。请在页面重新提交 ModelScope 导入。\n'
printf 'CDN 地址轮换后请重新执行，可将下载时观测到的域名或 IPv4 作为额外参数。\n'
