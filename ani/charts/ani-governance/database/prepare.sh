#!/bin/sh
# Existing Governance credentials are reused on upgrades.
# BusyBox ash in the existing Hook image supports pipefail.
# shellcheck disable=SC3040
set -euo pipefail
umask 077
cd /work
identity=/var/run/secrets/kubernetes.io/serviceaccount
printf 'Authorization: Bearer %s\n' "$(cat "$identity/token")" > authorization
api="https://${KUBERNETES_SERVICE_HOST}:${KUBERNETES_SERVICE_PORT_HTTPS}"
request() {
  curl --noproxy '*' --silent --show-error \
    --cacert "$identity/ca.crt" --header @authorization \
    --connect-timeout 10 --max-time 30 "$@"
}
read_secret() {
  if ! status=$(request --output "$3" --write-out '%{http_code}' \
    "$api/api/v1/namespaces/$1/secrets/$2"); then
    printf 'Cannot read Secret %s/%s\n' "$1" "$2" >&2
    exit 1
  fi
  case "$status" in
    200) return 0 ;;
    404) return 1 ;;
    *) printf 'Cannot read Secret %s/%s: HTTP %s\n' "$1" "$2" "$status" >&2; exit 1 ;;
  esac
}
create_secret() {
  status=$(request --request POST --header 'Content-Type: application/json' \
    --data-binary @"$1" --output created.json --write-out '%{http_code}' \
    "$api/api/v1/namespaces/$GOVERNANCE_NAMESPACE/secrets")
  if [ "$status" != 201 ]; then
    printf 'Cannot create Governance Secret: HTTP %s\n' "$status" >&2
    exit 1
  fi
}
if read_secret "$GOVERNANCE_NAMESPACE" ani-governance-config config.json; then
  config_exists=true
else
  config_exists=false
fi
if read_secret "$GOVERNANCE_NAMESPACE" ani-governance-auth auth.json; then
  auth_exists=true
else
  auth_exists=false
fi
if read_secret "$GOVERNANCE_NAMESPACE" ani-governance-jwt jwt.json; then
  jwt_exists=true
else
  jwt_exists=false
fi
if [ "$config_exists" = true ] && { [ "$auth_exists" = false ] || [ "$jwt_exists" = false ]; }; then
  printf 'Governance credentials are missing for existing config; refusing replacement\n' >&2
  exit 1
fi
if ! read_secret "$VALKEY_NAMESPACE" "$VALKEY_SECRET" valkey.json; then
  printf 'Shared Valkey Secret is missing\n' >&2
  exit 1
fi
jq -e --arg key "$VALKEY_PASSWORD_KEY" '.data[$key] | @base64d | length > 0' valkey.json > /dev/null
if [ "$auth_exists" = false ]; then
  jq -n --arg namespace "$GOVERNANCE_NAMESPACE" \
    --rawfile global generated-global-key --rawfile access generated-access-key '
    {apiVersion: "v1", kind: "Secret", type: "Opaque",
     metadata: {name: "ani-governance-auth", namespace: $namespace},
     data: {"global-encryption-key": ($global | @base64),
            "access-key-encryption-key": ($access | @base64),
            "admin-password": (env.GOVERNANCE_ADMIN_PASSWORD | @base64)}}' > auth.json
fi
if ! jq -e --argjson bytes "$GOVERNANCE_RANDOM_BYTES" --arg prefix "$GOVERNANCE_ADMIN_PASSWORD_PREFIX" '
  def hex: type == "string" and length == ($bytes * 2) and test("^[a-f0-9]+$");
  .type == "Opaque" and
  (.data["global-encryption-key"] | @base64d | hex) and
  (.data["access-key-encryption-key"] | @base64d | hex) and
  ((.data["global-encryption-key"] | @base64d) != (.data["access-key-encryption-key"] | @base64d)) and
  (.data["admin-password"] | @base64d | length > 0 and
    (. == env.GOVERNANCE_ADMIN_PASSWORD or (startswith($prefix) and (ltrimstr($prefix) | hex))))
' auth.json > /dev/null 2>&1; then
  printf 'Governance auth Secret has missing or invalid credentials\n' >&2
  exit 1
fi
if [ "$jwt_exists" = false ]; then
  jq -n --arg namespace "$GOVERNANCE_NAMESPACE" \
    --rawfile private generated-private.pem --rawfile public generated-public.pem '
    {apiVersion: "v1", kind: "Secret", type: "Opaque",
     metadata: {name: "ani-governance-jwt", namespace: $namespace},
     data: {"private.pem": ($private | @base64), "public.pem": ($public | @base64)}}' > jwt.json
fi
if ! jq -e '
  .type == "Opaque" and
  (.data["private.pem"] | @base64d | test("^-----BEGIN PRIVATE KEY-----\\r?\\n")) and
  (.data["public.pem"] | @base64d | test("^-----BEGIN PUBLIC KEY-----\\r?\\n"))
' jwt.json > /dev/null 2>&1; then
  printf 'Governance JWT Secret has missing or invalid PEM headers\n' >&2
  exit 1
fi
if [ "$config_exists" = true ]; then
  jq -e '.type == "Opaque"' config.json > /dev/null
  jq '.data["zz-secrets.yaml"] | @base64d | fromjson' config.json > old-config.json
  if ! jq -e --slurpfile valkey valkey.json --slurpfile jwt jwt.json --arg key "$VALKEY_PASSWORD_KEY" '
    .data.redis.password == ($valkey[0].data[$key] | @base64d) and
    .authn.jwt.private_key == ($jwt[0].data["private.pem"] | @base64d) and
    .authn.jwt.public_key == ($jwt[0].data["public.pem"] | @base64d)
  ' old-config.json > /dev/null; then
    printf 'Governance config differs from current Valkey or JWT credentials; refusing replacement\n' >&2
    exit 1
  fi
else
  printf '{"data":{"database":{}}}' > old-config.json
fi
if [ "$auth_exists" = false ]; then create_secret auth.json; fi
if [ "$jwt_exists" = false ]; then create_secret jwt.json; fi
fingerprint_annotation=ani.kubercloud.com/tenant-space-fingerprint-secret
if read_secret "$GOVERNANCE_NAMESPACE" "$GOVERNANCE_FINGERPRINT_SECRET" fingerprint.json; then
  if ! jq -e --arg key "$GOVERNANCE_FINGERPRINT_KEY" '
    .data[$key] | @base64d | fromjson |
    keys == ["current", "keys"] and (.keys | type == "object") and
    (.current as $current | .keys | has($current)) and
    (.keys | to_entries | all(
      (.key | test("^[A-Za-z0-9][A-Za-z0-9._-]{0,63}\\z")) and
      (.value | test("^[0-9a-f]{64}\\z"))))
  ' fingerprint.json > /dev/null 2>&1; then
    printf 'Governance fingerprint Secret %s has an invalid keyring\n' "$GOVERNANCE_FINGERPRINT_SECRET" >&2
    exit 1
  fi
else
  if [ "$config_exists" = true ] && jq -e --arg annotation "$fingerprint_annotation" \
    '(.metadata.annotations // {}) | has($annotation)' config.json > /dev/null; then
    printf 'Governance fingerprint Secret %s is missing; restore the original Secret\n' "$GOVERNANCE_FINGERPRINT_SECRET" >&2
    exit 1
  fi
  jq -n --arg namespace "$GOVERNANCE_NAMESPACE" --arg name "$GOVERNANCE_FINGERPRINT_SECRET" \
    --arg key "$GOVERNANCE_FINGERPRINT_KEY" --rawfile secret generated-fingerprint-key '
    {apiVersion: "v1", kind: "Secret", type: "Opaque", metadata: {namespace: $namespace, name: $name},
     data: {($key): ({current: "v1", keys: {v1: ($secret | rtrimstr("\n"))}} | tojson | @base64)}}
  ' > fingerprint.json
  create_secret fingerprint.json
fi
rm -f fingerprint.json generated-fingerprint-key
rm -f generated-global-key generated-access-key generated-private.pem generated-public.pem
jq -n --slurpfile previous old-config.json --slurpfile valkey valkey.json --slurpfile jwt jwt.json \
  --arg key "$VALKEY_PASSWORD_KEY" --arg address "$GOVERNANCE_REDIS_ADDRESS" --arg db "$GOVERNANCE_ASYNQ_DB" '
  ($valkey[0].data[$key] | @base64d) as $password |
  {data: {database: ($previous[0].data.database // {}), redis: {password: $password}},
   server: {asynq: {uri: ("redis://:" + ($password | @uri) + "@" + $address + "/" + $db)}},
   authn: {jwt: {private_key: ($jwt[0].data["private.pem"] | @base64d),
                 public_key: ($jwt[0].data["public.pem"] | @base64d)}}}
' > runtime-config.json
jq -n --slurpfile config runtime-config.json --slurpfile valkey valkey.json --arg key "$VALKEY_PASSWORD_KEY" \
  --arg annotation "$fingerprint_annotation" --arg secret "$GOVERNANCE_FINGERPRINT_SECRET" '
  {metadata: {annotations: {($annotation): $secret}},
   data: {"zz-secrets.yaml": ($config[0] | tojson | @base64), "session-redis-password": $valkey[0].data[$key]}}
' > config-patch.json
if [ "$config_exists" = true ]; then
  request --fail --request PATCH --header 'Content-Type: application/merge-patch+json' \
    --data-binary @config-patch.json \
    "$api/api/v1/namespaces/$GOVERNANCE_NAMESPACE/secrets/ani-governance-config" > /dev/null
else
  jq --arg namespace "$GOVERNANCE_NAMESPACE" '
    . + {apiVersion: "v1", kind: "Secret", type: "Opaque"}
    | .metadata += {name: "ani-governance-config", namespace: $namespace}
  ' config-patch.json > new-secret.json
  create_secret new-secret.json
fi
read_dsn() {
  curl --noproxy '*' --silent --show-error --fail \
    --cacert "$identity/ca.crt" --header @authorization \
    --connect-timeout 10 --max-time 30 \
    "$api/api/v1/namespaces/$GOVERNANCE_NAMESPACE/secrets/$1" |
    jq -er --arg key "$2" '.data[$key] | select(type == "string") | @base64d'
}
update_application() {
  name=$1 key=$2 application=$3
  original=$(read_dsn "$name" "$key") || return $?
  dsn=$(printf '%s' "$original" | sed 's/&application_name=[^&]*//g') || return $?
  dsn="$dsn&application_name=$application"
  if [ "$dsn" != "$original" ]; then
    jq -n --arg key "$key" --arg dsn "$dsn" '{data: {($key): ($dsn | @base64)}}' > credential.json || return $?
    curl --noproxy '*' --silent --show-error --fail \
      --cacert "$identity/ca.crt" --header @authorization \
      --connect-timeout 10 --max-time 30 --request PATCH \
      --header 'Content-Type: application/merge-patch+json' --data-binary @credential.json \
      "$api/api/v1/namespaces/$GOVERNANCE_NAMESPACE/secrets/$name" > /dev/null || return $?
    rm -f credential.json
  fi
  printf '%s' "$dsn"
}
owner=$(update_application "$GOVERNANCE_MIGRATION_SECRET" "$GOVERNANCE_MIGRATION_KEY" ani-governance-migration)
runtime=$(update_application "$GOVERNANCE_RUNTIME_SECRET" "$GOVERNANCE_RUNTIME_KEY" ani-governance)
password() {
  encoded=${1#*://}
  encoded=${encoded#*:}
  encoded=${encoded%%@*}
  # BusyBox printf decodes the URI escapes produced by PostgreSQL DSNs.
  printf '%b' "$(printf '%s' "$encoded" | sed 's/%/\\x/g')"
}
options="-c ani.governance_owner_password=$(password "$owner") -c ani.governance_runtime_password=$(password "$runtime")"
admin_password=$(jq -nr --rawfile password /admin/password '$password | @uri')
options=$(jq -nr --arg options "$options" '$options | @uri')
printf 'postgresql://postgres:%s@%s:5432/postgres?sslmode=disable&application_name=ani-governance-database&options=%s' \
  "$admin_password" "$POSTGRES_SERVICE" "$options" > admin.dsn
printf 'postgresql://postgres:%s@%s:5432/ani_governance?sslmode=disable&application_name=ani-governance-database' \
  "$admin_password" "$POSTGRES_SERVICE" > access.dsn
curl --noproxy '*' --silent --show-error --fail --cacert "$identity/ca.crt" \
  --header @authorization --connect-timeout 10 --max-time 30 \
  "$api/api/v1/namespaces/$GOVERNANCE_NAMESPACE/secrets/ani-governance-config" > config.json
jq --arg dsn "$runtime" '
  {data: {dsn: ($dsn | @base64), "zz-secrets.yaml":
    (.data["zz-secrets.yaml"] | @base64d | fromjson | .data.database.source = $dsn | tojson | @base64)}}
' config.json > patch.json
curl --noproxy '*' --silent --show-error --fail --cacert "$identity/ca.crt" \
  --header @authorization --connect-timeout 10 --max-time 30 --request PATCH \
  --header 'Content-Type: application/merge-patch+json' --data-binary @patch.json \
  "$api/api/v1/namespaces/$GOVERNANCE_NAMESPACE/secrets/ani-governance-config" > /dev/null
rm -f authorization config.json patch.json auth.json jwt.json valkey.json old-config.json runtime-config.json config-patch.json new-secret.json created.json
