#!/bin/sh
# BusyBox ash in the existing Hook image supports pipefail.
# shellcheck disable=SC3040
set -euo pipefail
umask 077
cd /work
identity=/var/run/secrets/kubernetes.io/serviceaccount
printf 'Authorization: Bearer %s\n' "$(cat "$identity/token")" > authorization
api="https://${KUBERNETES_SERVICE_HOST}:${KUBERNETES_SERVICE_PORT_HTTPS}"
read_dsn() {
  curl --noproxy '*' --silent --show-error --fail --cacert "$identity/ca.crt" --header @authorization \
    --connect-timeout 10 --max-time 30 \
    "$api/api/v1/namespaces/$KB_NAMESPACE/secrets/$1" |
    jq -er '.data.dsn | @base64d'
}
password() {
  encoded=${1#*://}
  encoded=${encoded#*:}
  encoded=${encoded%%@*}
  printf '%b' "$(printf '%s' "$encoded" | sed 's/%/\\x/g')"
}
migration=$(read_dsn "$KB_MIGRATION_SECRET")
runtime=$(read_dsn "$KB_RUNTIME_SECRET")
original=$runtime
runtime=$(printf '%s' "$runtime" | sed 's/?connect_timeout=[^&]*&/?/; s/?connect_timeout=[^&]*$//; s/&connect_timeout=[^&]*//g')
if [ "$runtime" != "$original" ]; then
  jq -n --arg dsn "$runtime" '{data: {dsn: ($dsn | @base64)}}' > credential.json
  curl --noproxy '*' --silent --show-error --fail --cacert "$identity/ca.crt" --header @authorization \
    --connect-timeout 10 --max-time 30 --request PATCH \
    --header 'Content-Type: application/merge-patch+json' --data-binary @credential.json \
    "$api/api/v1/namespaces/$KB_NAMESPACE/secrets/$KB_RUNTIME_SECRET" > /dev/null
  rm -f credential.json
fi
options="-c ani.kb_migration_password=$(password "$migration") -c ani.kb_runtime_password=$(password "$runtime")"
admin_password=$(jq -nr --rawfile password /admin/password '$password | @uri')
options=$(jq -nr --arg options "$options" '$options | @uri')
printf 'postgresql://postgres:%s@%s:5432/postgres?sslmode=disable&application_name=ani-kb-database&options=%s' \
  "$admin_password" "$POSTGRES_SERVICE" "$options" > admin.dsn
printf 'postgresql://postgres:%s@%s:5432/ani_kb?sslmode=disable&application_name=ani-kb-database' \
  "$admin_password" "$POSTGRES_SERVICE" > access.dsn
rm -f authorization
