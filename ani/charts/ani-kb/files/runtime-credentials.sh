#!/bin/sh
set -eu
umask 077
cd /work
identity=/var/run/secrets/kubernetes.io/serviceaccount
printf 'Authorization: Bearer %s\n' "$(cat "$identity/token")" > authorization
api="https://${KUBERNETES_SERVICE_HOST}:${KUBERNETES_SERVICE_PORT_HTTPS}"
request() {
  curl --noproxy '*' --silent --show-error --connect-timeout 10 --max-time 30 \
    --cacert "$identity/ca.crt" --header @authorization "$@"
}
request --fail "$api/api/v1/namespaces/ani-platform/secrets/ani-nats-auth" > nats.json
request --fail "$api/api/v1/namespaces/ani-platform/secrets/ani-valkey-auth" > valkey.json
nats=$(jq -er '.data.token | @base64d | @uri' nats.json)
valkey=$(jq -er '.data["valkey-password"] | @base64d | @uri' valkey.json)
jq -n --arg ns "$TARGET_NAMESPACE" --arg nats "nats://$nats@nats.ani-platform.svc.cluster.local:4222" \
  --arg valkey "redis://:$valkey@valkey.ani-platform.svc.cluster.local:6379/0" \
  '{apiVersion:"v1",kind:"Secret",metadata:{name:"ani-kb-credentials",namespace:$ns},type:"Opaque",stringData:{NATS_URL:$nats,VALKEY_URL:$valkey,MILVUS_TOKEN:"",EMBEDDING_API_KEY:"",VLLM_API_KEY:""}}' > wanted.json
url="$api/api/v1/namespaces/$TARGET_NAMESPACE/secrets"
status=$(request --output existing.json --write-out '%{http_code}' "$url/ani-kb-credentials")
case "$status" in
  200) request --fail -X PATCH -H 'Content-Type: application/merge-patch+json' --data-binary @wanted.json --output /dev/null "$url/ani-kb-credentials" ;;
  404) request --fail -X POST -H 'Content-Type: application/json' --data-binary @wanted.json --output /dev/null "$url" ;;
  *) echo "Read KB credentials failed (HTTP $status)." >&2; exit 1 ;;
esac
