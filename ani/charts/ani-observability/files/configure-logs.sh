#!/bin/sh
# Prepare the existing OpenSearch log reader before starting Observability.
# BusyBox ash in the existing Hook image supports pipefail.
# shellcheck disable=SC3040
set -euo pipefail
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
secrets="$api/api/v1/namespaces/$OBS_NAMESPACE/secrets"
target="$secrets/$CREDENTIALS_SECRET"
status=$(request --output existing.json --write-out '%{http_code}' "$target")
case "$status" in
  200|404) ;;
  *) printf 'Read log credentials failed (HTTP %s).\n' "$status" >&2; exit 1 ;;
esac
request --fail --output ca.json "$api/api/v1/namespaces/$OPENSEARCH_NAMESPACE/secrets/$OPENSEARCH_CA_SECRET"
request --fail --output admin.json "$api/api/v1/namespaces/$OPENSEARCH_NAMESPACE/secrets/$OPENSEARCH_ADMIN_SECRET"
request --fail --output redis.json "$api/api/v1/namespaces/$REDIS_NAMESPACE/secrets/$REDIS_SECRET"
jq -jr '.data["ca.crt"] | @base64d' ca.json > ca.crt
jq -jr '.data["tls.crt"] | @base64d' admin.json > admin.crt
jq -jr '.data["tls.key"] | @base64d' admin.json > admin.key
jq -jr --arg key "$REDIS_PASSWORD_KEY" '.data[$key] | @base64d' redis.json > redis-password
if [ "$status" = 404 ]; then
  printf '%s' ani-obs-logs-reader > username
  head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n' > password
  head -c 32 /dev/urandom > token-hmac-key
  hmac=$(base64 < token-hmac-key | tr -d '\n')
  jq -n --arg ns "$OBS_NAMESPACE" --arg name "$CREDENTIALS_SECRET" --arg hmac "$hmac" \
    --rawfile ca ca.crt --rawfile username username --rawfile password password --rawfile redis redis-password '
    {apiVersion:"v1",kind:"Secret",metadata:{namespace:$ns,name:$name},type:"Opaque",data:{
      "ca.crt":($ca|@base64),username:($username|@base64),password:($password|@base64),
      "redis-password":($redis|@base64),"token-hmac-key":$hmac}}' > secret.json
  # Persist identity before the external API calls. A later failure/retry uses
  # the same password and signing key rather than creating a second identity.
  status=$(request --request POST --header 'Content-Type: application/json' \
    --data-binary @secret.json --output created.json --write-out '%{http_code}' "$secrets")
  case "$status" in
    201) mv created.json existing.json ;;
    409) request --fail --output existing.json "$target" ;;
    *) printf 'Create log credentials failed (HTTP %s).\n' "$status" >&2; exit 1 ;;
  esac
fi
jq -jr '.data.username | @base64d' existing.json > username
jq -jr '.data.password | @base64d' existing.json > password
reader=$(jq -nr --rawfile name username '$name | @uri')
role=ani_obs_logs_reader
jq --arg prefix "$INDEX_PREFIX" '.index_permissions[].index_patterns=[$prefix+"*"]' /scripts/reader-role.json > role.json
jq -n --rawfile password password --arg role "$role" '{password:$password,backend_roles:[$role],attributes:{}}' > user.json
jq -n --arg role "$role" '{backend_roles:[$role],hosts:[],users:[]}' > mapping.json
for pair in "roles/$role:role.json" "internalusers/$reader:user.json" "rolesmapping/$role:mapping.json"; do
  path=${pair%%:*}; file=${pair#*:}
  curl --noproxy '*' --silent --show-error --fail --connect-timeout 10 --max-time 60 \
    --cert admin.crt --key admin.key --cacert ca.crt -H 'Content-Type: application/json' \
    --request PUT --data-binary "@$file" --output response.json \
    "${OPENSEARCH_ENDPOINT%/}/_plugins/_security/api/$path" || {
      result=$?
      printf 'OpenSearch log reader configuration failed: %s.\n' "$path" >&2
      exit "$result"
    }
done

# Synchronize source CA/Valkey files after the reader is configured. Preserve
# the saved username/password/HMAC and all other Secret data and metadata.
jq --rawfile ca ca.crt --rawfile redis redis-password \
  '.data + {"ca.crt":($ca|@base64),"redis-password":($redis|@base64)}' existing.json > data.json
if ! jq -e --slurpfile next data.json '.data == $next[0]' existing.json >/dev/null; then
  jq -n --slurpfile old existing.json --slurpfile data data.json '
    [{op:"test",path:"/metadata/resourceVersion",value:$old[0].metadata.resourceVersion},
     {op:"replace",path:"/data",value:$data[0]}]' > patch.json
  request --fail --request PATCH --header 'Content-Type: application/json-patch+json' \
    --data-binary @patch.json --output /dev/null "$target"
fi
echo 'Observability log reader configured; saved credentials preserved.'
