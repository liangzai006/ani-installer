#!/bin/sh
# The Hook reads existing credentials; it never rotates or copies their Secrets.
# BusyBox ash in the existing Hook image supports pipefail.
# shellcheck disable=SC3040
set -euo pipefail
umask 077
cd /work
identity=/var/run/secrets/kubernetes.io/serviceaccount
printf 'Authorization: Bearer %s\n' "$(cat "$identity/token")" > authorization
api="https://${KUBERNETES_SERVICE_HOST}:${KUBERNETES_SERVICE_PORT_HTTPS}"
read_dsn() {
  curl --noproxy '*' --silent --show-error --fail \
    --cacert "$identity/ca.crt" --header @authorization \
    --connect-timeout 10 --max-time 30 \
    "$api/api/v1/namespaces/$INFERENCE_NAMESPACE/secrets/$1" |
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
      "$api/api/v1/namespaces/$INFERENCE_NAMESPACE/secrets/$name" > /dev/null || return $?
    rm -f credential.json
  fi
  printf '%s' "$dsn"
}
owner=$(update_application "$INFERENCE_MIGRATION_SECRET" "$INFERENCE_MIGRATION_KEY" ani-inference-migration)
runtime=$(update_application "$INFERENCE_RUNTIME_SECRET" "$INFERENCE_RUNTIME_KEY" ani-inference)
password() {
  encoded=${1#*://}
  encoded=${encoded#*:}
  encoded=${encoded%%@*}
  # BusyBox printf decodes the URI escapes produced by PostgreSQL DSNs.
  printf '%b' "$(printf '%s' "$encoded" | sed 's/%/\\x/g')"
}
options="-c ani.inference_owner_password=$(password "$owner") -c ani.inference_runtime_password=$(password "$runtime")"
admin_password=$(jq -nr --rawfile password /admin/password '$password | @uri')
options=$(jq -nr --arg options "$options" '$options | @uri')
printf 'postgresql://postgres:%s@%s:5432/postgres?sslmode=disable&application_name=ani-inference-database&options=%s' \
  "$admin_password" "$POSTGRES_SERVICE" "$options" > admin.dsn
printf 'postgresql://postgres:%s@%s:5432/ani_inference?sslmode=disable&application_name=ani-inference-database' \
  "$admin_password" "$POSTGRES_SERVICE" > access.dsn
rm -f authorization
