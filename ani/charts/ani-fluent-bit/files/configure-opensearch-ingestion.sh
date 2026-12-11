#!/bin/sh
# Apply the container-log ingestion configuration before starting Fluent Bit.
# BusyBox ash in the existing Hook image supports pipefail.
# shellcheck disable=SC3040
set -euo pipefail
set +x
umask 077

endpoint=${OPENSEARCH_ENDPOINT:?OPENSEARCH_ENDPOINT is required}
private_dir=$(mktemp -d /work/ani-log-ingestion.XXXXXX)
trap 'rm -rf -- "$private_dir"' EXIT

# The Hook projects only the named admin certificate. It has no Kubernetes
# token or API permissions, and the collector never receives this certificate.
request() {
  method=$1 path=$2 output=$3
  shift 3
  if ! status=$(curl --noproxy '*' --silent --show-error \
      --connect-timeout 10 --max-time 60 \
      --cacert /tls/ca.crt --cert /tls/tls.crt --key /tls/tls.key \
      -H 'Content-Type: application/json' -X "$method" \
      --output "$output" --write-out '%{http_code}' "$endpoint$path" "$@"); then
    echo "OpenSearch ingestion: $method $path request failed" >&2
    return 1
  fi
  case "$status" in
    2??) ;;
    *) echo "OpenSearch ingestion: $method $path returned HTTP $status" >&2; return 1 ;;
  esac
}

# Keep application payloads without indexing their variable field types. Only
# stable fields are projected into ani_log; the original log line is retained.
cat > "$private_dir/normalize.painless" <<'PAINLESS'
def payload = ctx.remove('log_processed');
if (payload instanceof Map) {
    ctx.log_payload = payload;
}
def fixed = new HashMap();
def p = ctx.log_payload;
def level = null;
def message = null;
if (p instanceof Map) {
    level = p.level;
    if (p.msg instanceof String) {
        message = p.msg;
    } else if (p.message instanceof String) {
        message = p.message;
    }
    for (def key : ['trace_id', 'request_id', 'event', 'step', 'reason', 'operation_id', 'resource_id']) {
        if (p[key] instanceof String) {
            fixed[key] = p[key];
        }
    }
    if (p['service.name'] instanceof String) {
        fixed.service = p['service.name'];
    }
    if (p.error instanceof String) {
        fixed.error = p.error;
    }
}
fixed.level = level instanceof String ? level.toLowerCase() : 'unknown';
if (!(message instanceof String) && ctx.log instanceof String) {
    message = ctx.log;
}
if (message instanceof String) {
    fixed.message = message;
}
def k = ctx.kubernetes;
if (k instanceof Map && k.container_name instanceof String) {
    fixed.component = k.container_name;
}
ctx.ani_log = fixed;
PAINLESS

cat > "$private_dir/identity.painless" <<'PAINLESS'
ctx.ani_log.remove('context_container_id');
ctx.ani_log.remove('context_pod_uid');
if (ctx.ani_kubernetes_identity_version != 'container-id-v1' || !(ctx.kubernetes instanceof Map)) {
    return;
}
def containerID = ctx.kubernetes.docker_id;
if (containerID instanceof String && !containerID.isEmpty()) {
    ctx.ani_log.context_container_id = containerID;
}
def podUID = ctx.kubernetes.pod_id;
if (podUID instanceof String && !podUID.isEmpty()) {
    ctx.ani_log.context_pod_uid = podUID;
}
PAINLESS

pipeline=ani-component-log-normalize-v1
jq -n --rawfile normalize "$private_dir/normalize.painless" \
  --rawfile identity "$private_dir/identity.painless" '{
    description: "Preserve application payloads and index stable component log fields",
    processors: [
      {script: {tag: "ani-component-log-fields-v1", lang: "painless", source: $normalize}},
      {script: {tag: "ani-observability-context-identity-v1", lang: "painless", source: $identity}}
    ]
  }' > "$private_dir/pipeline.json"
request PUT "/_ingest/pipeline/$pipeline" "$private_dir/response.json" \
  --data-binary "@$private_dir/pipeline.json"

cat > "$private_dir/mappings.json" <<'JSON'
{
  "dynamic": false,
  "properties": {
    "@timestamp": {"type": "date"},
    "kubernetes": {
      "type": "object",
      "dynamic": false,
      "properties": {
        "namespace_name": {"type": "text", "fields": {"keyword": {"type": "keyword", "ignore_above": 256}}},
        "pod_name": {"type": "text", "fields": {"keyword": {"type": "keyword", "ignore_above": 256}}},
        "container_name": {"type": "text", "fields": {"keyword": {"type": "keyword", "ignore_above": 256}}},
        "host": {"type": "text", "fields": {"keyword": {"type": "keyword", "ignore_above": 256}}},
        "docker_id": {"type": "keyword"},
        "pod_id": {"type": "keyword"}
      }
    },
    "ani_log": {
      "type": "object",
      "dynamic": false,
      "properties": {
        "level": {"type": "keyword"},
        "component": {"type": "keyword"},
        "service": {"type": "keyword"},
        "event": {"type": "keyword"},
        "step": {"type": "keyword"},
        "reason": {"type": "keyword"},
        "operation_id": {"type": "keyword"},
        "resource_id": {"type": "keyword"},
        "trace_id": {"type": "keyword"},
        "request_id": {"type": "keyword"},
        "context_container_id": {"type": "keyword"},
        "context_pod_uid": {"type": "keyword"},
        "message": {"type": "text"},
        "error": {"type": "text"}
      }
    },
    "log": {"type": "text", "fields": {"keyword": {"type": "keyword", "ignore_above": 256}}},
    "stream": {"type": "text", "fields": {"keyword": {"type": "keyword", "ignore_above": 256}}},
    "log_payload": {"type": "object", "enabled": false},
    "ani_kubernetes_identity_version": {"type": "keyword"}
  }
}
JSON

# Older dynamically mapped indices may store the raw Kubernetes IDs as text.
# Keep those types; context searches use the new ani_log keyword fields.
jq 'del(.properties.kubernetes.properties.docker_id, .properties.kubernetes.properties.pod_id)' \
  "$private_dir/mappings.json" > "$private_dir/existing-mappings.json"
# Existing records are retained. Added fields apply to future writes; old
# records are not reindexed or retroactively given normalized fields.
request PUT '/ani-logs-*/_mapping?allow_no_indices=true' "$private_dir/response.json" \
  --data-binary "@$private_dir/existing-mappings.json"

# Preserve the installed template's settings and mappings, including the
# original shard/replica configuration, while configuring future day indices.
request GET /_index_template/ani-logs "$private_dir/template-before.json"
jq --arg pipeline "$pipeline" --slurpfile mappings "$private_dir/mappings.json" \
  '.index_templates[0].index_template
    | .template.mappings = ((.template.mappings // {}) * $mappings[0])
    | .template.settings.index.default_pipeline = $pipeline' \
  "$private_dir/template-before.json" > "$private_dir/template-after.json"
request PUT /_index_template/ani-logs "$private_dir/response.json" \
  --data-binary "@$private_dir/template-after.json"

# Fresh installs have no day index yet. Existing installations also need the
# pipeline on today's index before the collector resumes buffered writes.
jq -n --arg pipeline "$pipeline" '{index:{default_pipeline:$pipeline}}' > "$private_dir/settings.json"
request PUT '/ani-logs-*/_settings?allow_no_indices=true' "$private_dir/response.json" \
  --data-binary "@$private_dir/settings.json"
echo 'OpenSearch ingestion configured'
