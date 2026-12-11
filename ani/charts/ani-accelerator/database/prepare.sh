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
    "$api/api/v1/namespaces/$ACCELERATOR_NAMESPACE/secrets/$1" |
    jq -er --arg key "$2" '.data[$key] | select(type == "string") | @base64d'
}
update_application() {
  name=$1 key=$2 application=$3
  original=$(read_dsn "$name" "$key") || return $?
  dsn=$(printf '%s' "$original" | sed 's/&application_name=[^&]*//g') || return $?
  dsn="$dsn&application_name=$application"
  if [ "$application" = ani-accelerator-migration ]; then
    dsn=$(printf '%s' "$dsn" | sed 's/&options=-c%20role%3Dani_accelerator_owner//g') || return $?
    dsn="$dsn&options=-c%20role%3Dani_accelerator_owner"
  fi
  if [ "$dsn" != "$original" ]; then
    jq -n --arg key "$key" --arg dsn "$dsn" '{data: {($key): ($dsn | @base64)}}' > credential.json || return $?
    curl --noproxy '*' --silent --show-error --fail \
      --cacert "$identity/ca.crt" --header @authorization \
      --connect-timeout 10 --max-time 30 --request PATCH \
      --header 'Content-Type: application/merge-patch+json' --data-binary @credential.json \
      "$api/api/v1/namespaces/$ACCELERATOR_NAMESPACE/secrets/$name" > /dev/null || return $?
    rm -f credential.json
  fi
  printf '%s' "$dsn"
}
owner=$(update_application "$ACCELERATOR_MIGRATION_SECRET" "$ACCELERATOR_MIGRATION_KEY" ani-accelerator-migration)
runtime=$(update_application "$ACCELERATOR_RUNTIME_SECRET" "$ACCELERATOR_RUNTIME_KEY" ani-accelerator)
password() {
  encoded=${1#*://}
  encoded=${encoded#*:}
  encoded=${encoded%%@*}
  # BusyBox printf decodes the URI escapes produced by PostgreSQL DSNs.
  printf '%b' "$(printf '%s' "$encoded" | sed 's/%/\\x/g')"
}
options="-c ani.accelerator_owner_password=$(password "$owner") -c ani.accelerator_runtime_password=$(password "$runtime")"
admin_password=$(jq -nr --rawfile password /admin/password '$password | @uri')
options=$(jq -nr --arg options "$options" '$options | @uri')
printf '%s' "$owner" | sed 's#^\([^:]*://[^:]*\):[^@]*@#\1@#' > migration.dsn
escaped_password=$(password "$owner" | sed 's/\\/\\\\/g; s/:/\\:/g')
printf '*:*:ani_accelerator:ani_accelerator_migrator:%s\n' "$escaped_password" > migration.pgpass
printf 'postgresql://postgres:%s@%s:5432/postgres?sslmode=disable&application_name=ani-accelerator-database&options=%s' \
  "$admin_password" "$POSTGRES_SERVICE" "$options" > admin.dsn
printf 'postgresql://postgres:%s@%s:5432/ani_accelerator?sslmode=disable&application_name=ani-accelerator-database' \
  "$admin_password" "$POSTGRES_SERVICE" > access.dsn
rm -f authorization
