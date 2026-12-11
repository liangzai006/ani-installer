#!/bin/sh
# Create the session Secret once. Existing ticket keys and Redis URLs survive
# upgrades, failed installations and retries; private files stay in memory.
set -eu
umask 077
cd /work
identity=/var/run/secrets/kubernetes.io/serviceaccount
token=$(cat "$identity/token")
printf 'Authorization: Bearer %s\n' "$token" > authorization
api="https://${KUBERNETES_SERVICE_HOST}:${KUBERNETES_SERVICE_PORT_HTTPS}"
request() {
  curl --noproxy '*' --silent --show-error --cacert "$identity/ca.crt" \
    --header @authorization --connect-timeout 10 --max-time 30 "$@"
}
secrets="$api/api/v1/namespaces/$SESSION_NAMESPACE/secrets"
status=$(request --output existing.json --write-out '%{http_code}' "$secrets/$SESSION_SECRET")
case "$status" in
  200)
    if jq -e '.data["redis-url"] != null and .data["ticket-encryption-key"] != null' existing.json >/dev/null; then
      echo 'Session Gateway credentials preserved.'; exit 0
    fi
    ;;
  404) ;;
  *) printf 'Read Session Gateway credentials failed (HTTP %s).\n' "$status" >&2; exit 1 ;;
esac

request --fail --output valkey.json "$api/api/v1/namespaces/$VALKEY_NAMESPACE/secrets/$VALKEY_SECRET"
jq -jr --arg key "$VALKEY_PASSWORD_KEY" '.data[$key] | @base64d' valkey.json > password
printf 'redis://:%s@%s/%s' "$(jq -nr --rawfile password password '$password|@uri')" "$VALKEY_ADDRESS" "$VALKEY_DATABASE" > redis-url
if jq -e '.data["ticket-encryption-key"] != null' existing.json >/dev/null 2>&1; then
  jq -jr '.data["ticket-encryption-key"]|@base64d' existing.json > ticket-key
else
  head -c 32 /dev/urandom > ticket-key
fi
ticket=$(base64 < ticket-key | tr -d '\n')
jq -n --arg namespace "$SESSION_NAMESPACE" --arg name "$SESSION_SECRET" \
  --rawfile url redis-url --arg ticket "$ticket" '
  {apiVersion:"v1",kind:"Secret",metadata:{namespace:$namespace,name:$name},type:"Opaque",
    data:{"redis-url":($url|@base64),"ticket-encryption-key":$ticket}}' > secret.json
status=$(request --request POST --header 'Content-Type: application/json' \
  --data-binary @secret.json --output created.json --write-out '%{http_code}' "$secrets")
if [ "$status" = 409 ]; then
  request --fail --output existing.json "$secrets/$SESSION_SECRET"
  if jq -e '.data["redis-url"] != null and .data["ticket-encryption-key"] != null' existing.json >/dev/null; then exit 0; fi
  jq --slurpfile wanted secret.json '$wanted[0].data + .data' existing.json > completed-data.json
  jq --slurpfile data completed-data.json '[{op:"test",path:"/metadata/resourceVersion",value:.metadata.resourceVersion},{op:"replace",path:"/data",value:$data[0]}]' existing.json > patch.json
  request --fail -X PATCH -H 'Content-Type: application/json-patch+json' --data-binary @patch.json --output /dev/null "$secrets/$SESSION_SECRET"
  echo 'Session Gateway credentials completed.'
  exit 0
fi
case "$status" in
  201) echo 'Session Gateway credentials created.' ;;
  *) printf 'Create Session Gateway credentials failed (HTTP %s).\n' "$status" >&2; exit 1 ;;
esac
