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
    "$api/api/v1/namespaces/$RESOURCE_NAMESPACE/secrets/$1" |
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
      "$api/api/v1/namespaces/$RESOURCE_NAMESPACE/secrets/$name" > /dev/null || return $?
    rm -f credential.json
  fi
  printf '%s' "$dsn"
}
owner=$(update_application "$RESOURCE_MIGRATION_SECRET" "$RESOURCE_MIGRATION_KEY" ani-resource-migration)
runtime=$(update_application "$RESOURCE_RUNTIME_SECRET" "$RESOURCE_RUNTIME_KEY" ani-resource)
image_owner=$(update_application "$RESOURCE_IMAGE_MIGRATION_SECRET" "$RESOURCE_MIGRATION_KEY" ani-resource-image-migration)
image=$(update_application "$RESOURCE_IMAGE_SECRET" dsn ani-resource-image)
net_owner=$(update_application "$RESOURCE_NETWORK_MIGRATION_SECRET" "$RESOURCE_MIGRATION_KEY" ani-resource-network-migration)
network=$(update_application "$RESOURCE_NETWORK_SECRET" dsn ani-resource-network)
password() {
  encoded=${1#*://}
  encoded=${encoded#*:}
  encoded=${encoded%%@*}
  # BusyBox printf decodes the URI escapes produced by PostgreSQL DSNs.
  printf '%b' "$(printf '%s' "$encoded" | sed 's/%/\\x/g')"
}
options="-c ani.resource_owner_password=$(password "$owner") -c ani.resource_runtime_password=$(password "$runtime") -c ani.resource_image_owner_password=$(password "$image_owner") -c ani.resource_image_password=$(password "$image") -c ani.resource_net_owner_password=$(password "$net_owner") -c ani.resource_net_runtime_password=$(password "$network")"
admin_password=$(jq -nr --rawfile password /admin/password '$password | @uri')
options=$(jq -nr --arg options "$options" '$options | @uri')
printf 'postgresql://postgres:%s@%s:5432/postgres?sslmode=disable&application_name=ani-resource-database&options=%s' \
  "$admin_password" "$POSTGRES_SERVICE" "$options" > admin.dsn
for kind in compute network image; do
  printf 'postgresql://postgres:%s@%s:5432/ani_resource_%s?sslmode=disable&application_name=ani-resource-database' \
    "$admin_password" "$POSTGRES_SERVICE" "$kind" > "$kind-access.dsn"
done
if [ "$RESOURCE_GOVERNANCE_ENABLED" = true ]; then
  curl --noproxy '*' --silent --show-error --fail --cacert "$identity/ca.crt" \
    --header @authorization --connect-timeout 10 --max-time 30 \
    "$api/api/v1/namespaces/$RESOURCE_NAMESPACE/secrets/$RESOURCE_CONFIG_SECRET" > config.json
  jq --arg network "$network" --arg image "$image" '
    {data: {"image-database.dsn": ($image | @base64), "config.yaml":
      (.data["config.yaml"] | @base64d | fromjson | .network.database_dsn = $network | tojson | @base64)}}
  ' config.json > patch.json
  curl --noproxy '*' --silent --show-error --fail --cacert "$identity/ca.crt" \
    --header @authorization --connect-timeout 10 --max-time 30 --request PATCH \
    --header 'Content-Type: application/merge-patch+json' --data-binary @patch.json \
    "$api/api/v1/namespaces/$RESOURCE_NAMESPACE/secrets/$RESOURCE_CONFIG_SECRET" > /dev/null
  rm -f config.json patch.json
fi
rm -f authorization
