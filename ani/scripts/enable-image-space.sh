#!/usr/bin/env bash
# 给当前登录租户开通镜像空间。用法：bash enable-image-space.sh [租户Console根地址]
set -euo pipefail
set +x
umask 077

gov_url=${1:-}
[[ -n "$gov_url" ]] || read -rp '租户Console根地址，例如 http://192.168.102.66:30081（不加/api/v1）: ' gov_url
gov_url=${gov_url%/}
read -rp '租户名称，例如 tenant-a: ' tenant
read -rp '租户账号 [admin]: ' username
username=${username:-admin}
read -rsp '账号密码: ' password
printf '\n'

temporary=$(mktemp -d)
trap 'rm -rf -- "$temporary"' EXIT
curl_options=(--noproxy '*' --silent --show-error --connect-timeout 10 --max-time 90)
if [[ -n ${ANI_CA_FILE:-} ]]; then curl_options+=(--cacert "$ANI_CA_FILE"); fi

status=$(printf '%s' "$password" |
  jq -Rs --arg tenant "$tenant" --arg username "$username" '{tenant_name:$tenant,username:$username,password:.}' |
  curl "${curl_options[@]}" "$gov_url/api/v1/auth/password/login" -H 'Content-Type: application/json' --data-binary @- -o "$temporary/login.json" -w '%{http_code}')
unset password
if [[ "$status" != 200 ]]; then
  printf '登录失败：HTTP %s\n' "$status" >&2
  jq '{code,reason,message,metadata}' "$temporary/login.json" >&2
  exit 1
fi
token=$(jq -er '.access_token | select(type=="string" and length>0)' "$temporary/login.json")
printf 'header = "Authorization: Bearer %s"\n' "$token" > "$temporary/auth.conf"
unset token

state_id=$(printf '%s\n%s\n%s\n' "$gov_url" "$tenant" "$username" | sha256sum | cut -c1-24)
state_dir="${IMAGE_SPACE_STATE_DIR:-${XDG_STATE_HOME:-$HOME/.local/state}/ani-image-space/$state_id}"
mkdir -p "$state_dir"
request="$state_dir/enable-request.json"

show_space() {
  jq '{spaceId,projectName,registryAuthority,state,reason,pullCredentialGeneration}' "$1"
}
status=$(curl "${curl_options[@]}" --config "$temporary/auth.conf" "$gov_url/api/v1/images/space" -o "$temporary/space.json" -w '%{http_code}')
case "$status" in
  200)
    if [[ $(jq -r '.state' "$temporary/space.json") == available ]]; then
      show_space "$temporary/space.json"
      printf '镜像空间已开通。可在 Console 镜像仓库获取发布凭据，推送后登记镜像。\n'
      exit 0
    fi
    if [[ ! -f "$request" ]]; then
      show_space "$temporary/space.json"
      printf '该空间已有未完成的开通记录，需要原开通请求继续处理。请保留上面的状态和报错。\n' >&2
      exit 1
    fi
    ;;
  404)
    reason=$(jq -r '.reason // ""' "$temporary/space.json")
    if [[ "$reason" != SPACE_NOT_FOUND ]]; then
      printf '读取镜像空间失败：HTTP %s\n' "$status" >&2
      jq '{code,reason,message,metadata}' "$temporary/space.json" >&2
      exit 1
    fi
    ;;
  *)
    printf '读取镜像空间失败：HTTP %s\n' "$status" >&2
    jq '{code,reason,message,metadata}' "$temporary/space.json" >&2
    exit 1
    ;;
esac

if [[ ! -f "$request" ]]; then
  read -rp "新空间标识 [tenant-$tenant]，可用小写字母、数字和横线: " slug
  slug=${slug:-tenant-$tenant}
  key="enable-image-space-$(cat /proc/sys/kernel/random/uuid)"
  jq -n --arg slug "$slug" --arg key "$key" '{slug:$slug,idempotencyKey:$key}' > "$request"
fi
printf '开通请求已保存：%s；失败后使用同一地址、账号重跑即可复用。\n' "$request"
status=$(curl "${curl_options[@]}" --config "$temporary/auth.conf" "$gov_url/api/v1/images/space:enable" -H 'Content-Type: application/json' --data-binary "@$request" -o "$temporary/enable.json" -w '%{http_code}')
if [[ "$status" != 200 ]]; then
  printf '开通失败：HTTP %s\n' "$status" >&2
  jq '{code,reason,message,metadata}' "$temporary/enable.json" >&2
  exit 1
fi
show_space "$temporary/enable.json"
if [[ $(jq -r '.state' "$temporary/enable.json") != available ]]; then
  printf '空间尚未 available。请保留返回状态，用同一地址、账号重跑。\n' >&2
  exit 1
fi
printf '镜像空间开通成功。可在 Console 镜像仓库获取发布凭据，推送后登记镜像。\n'
