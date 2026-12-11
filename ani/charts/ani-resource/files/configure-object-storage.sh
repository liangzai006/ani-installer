#!/bin/sh
# Runs only in the Resource pre-install/pre-upgrade Job. No private data is
# printed or stored in Helm values, a ConfigMap, or the container filesystem.
set -eu
umask 077
cd /work
identity=/var/run/secrets/kubernetes.io/serviceaccount
token=$(cat "$identity/token")
printf 'Authorization: Bearer %s\n' "$token" > authorization
api="https://${KUBERNETES_SERVICE_HOST}:${KUBERNETES_SERVICE_PORT_HTTPS}"
request() {
  curl --noproxy '*' --silent --show-error --fail \
    --cacert "$identity/ca.crt" --header @authorization \
    --connect-timeout 10 --max-time 30 "$@"
}
source_api="$api/api/v1/namespaces/$S3_NAMESPACE"
target_api="$api/api/v1/namespaces/$RESOURCE_NAMESPACE/secrets/$RUNTIME_SECRET"
request "$source_api/secrets/$S3_SECRET" > source.json
request "$source_api/configmaps/$S3_CA" > ca.json
request "$target_api" > runtime.json

# Resource requires a regular credentials file rather than separate env vars.
jq -er '"access_key=" + (.data.RUSTFS_ACCESS_KEY | @base64d) +
  "\nsecret_key=" + (.data.RUSTFS_SECRET_KEY | @base64d)' source.json > object-storage.credentials
jq -er '.data["ca.crt"] | select(type == "string" and length > 0)' ca.json > object-storage-ca.crt
jq -er '.data["config.yaml"] | @base64d | fromjson' runtime.json > config-before.yaml
jq --arg endpoint "https://$S3_SERVICE.$S3_NAMESPACE.svc.cluster.local:9000" \
  --arg browser "$BROWSER_ENDPOINT" --arg prefix "$BUCKET_PREFIX" '
  .object_storage = ({endpoint:$endpoint, browser_endpoint:$browser,
    region:"us-east-1", path_style:true,
    credentials_file:"/run/ani-resource/object-storage.credentials",
    ca_file:"/run/ani-resource/object-storage-ca.crt",
    tenant_bucket_prefix:$prefix, bucket_namespace_id:.network.cluster_id} +
    (.object_storage // {})) |
  .object_storage.browser_endpoint = $browser' config-before.yaml > config.yaml

# Preserve the exact original config bytes when its content is unchanged.
config=$(jq -r '.data["config.yaml"]' runtime.json)
if ! jq -e --slurpfile next config.yaml '. == $next[0]' config-before.yaml >/dev/null; then
  config=$(base64 < config.yaml | tr -d '\n')
fi
jq --arg config "$config" --rawfile credentials object-storage.credentials \
  --rawfile ca object-storage-ca.crt '
  .data + {"config.yaml":$config,"object-storage.credentials":($credentials|@base64),
    "object-storage-ca.crt":($ca|@base64)}' runtime.json > data.json
if jq -e --slurpfile next data.json '.data == $next[0]' runtime.json >/dev/null; then
  echo 'Resource object storage configuration is unchanged.'
  exit 0
fi

# The hash and release revision let the existing Installer rollback restore
# this Hook's write, while refusing to overwrite a later, unrelated writer.
checksum=$(jq -Sc . data.json | sha256sum | cut -d' ' -f1)
jq -n --slurpfile old runtime.json --slurpfile data data.json \
  --arg update "$HOOK_UPDATE_ID" --arg checksum "$checksum" '
  [{op:"test",path:"/metadata/resourceVersion",value:$old[0].metadata.resourceVersion},
   {op:"replace",path:"/data",value:$data[0]},
   {op:"add",path:"/metadata/annotations",value:(($old[0].metadata.annotations // {}) +
     {"ani.io/object-storage-hook-update":$update,"ani.io/object-storage-hook-sha256":$checksum})}]' > patch.json
request --request PATCH --header 'Content-Type: application/json-patch+json' \
  --data-binary @patch.json --output /dev/null "$target_api"
echo 'Resource object storage configuration prepared.'
