#!/bin/sh
# Complete OpenSearch initialization inside its Helm release.
set -eu
set +x
umask 077
cd /work

if [ "$RESTART_OPENSEARCH" = true ]; then
  identity=/var/run/secrets/kubernetes.io/serviceaccount
  printf 'Authorization: Bearer %s\n' "$(cat "$identity/token")" > authorization
  statefulset="https://${KUBERNETES_SERVICE_HOST}:${KUBERNETES_SERVICE_PORT_HTTPS}/apis/apps/v1/namespaces/$POD_NAMESPACE/statefulsets/$OPENSEARCH_STATEFULSET"
  kube_request() {
    curl --noproxy '*' --silent --show-error --fail --cacert "$identity/ca.crt" \
      --header @authorization --connect-timeout 10 --max-time 30 "$@"
  }
  jq -n --arg stamp "$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
    '{spec:{template:{metadata:{annotations:{"ani.io/opensearch-security-initialized-at":$stamp}}}}}' > restart.json
  kube_request --request PATCH --header 'Content-Type: application/merge-patch+json' \
    --data-binary @restart.json --output restarted.json "$statefulset"
  generation=$(jq -r '.metadata.generation' restarted.json)
  # Preserve the original first-initialization restart before configuring logs.
  while :; do
    kube_request --output statefulset.json "$statefulset"
    if jq -e --argjson generation "$generation" \
      '.status.observedGeneration >= $generation and
       (.status.readyReplicas // 0) == (.spec.replicas // 1) and
       (.status.updatedReplicas // 0) == (.spec.replicas // 1) and
       .status.currentRevision == .status.updateRevision and
       (.status.updateRevision // "") != ""' statefulset.json >/dev/null; then
      break
    fi
    sleep 3
  done
fi

request() {
  curl --noproxy '*' --silent --show-error --cacert /admin-tls/ca.crt \
    --cert /admin-tls/tls.crt --key /admin-tls/tls.key \
    --connect-timeout 10 --max-time 60 "$@"
}

# The security plugin finishes loading asynchronously after its first restart.
until request --fail --output /dev/null "$OPENSEARCH_ENDPOINT/_cluster/health?wait_for_status=yellow&timeout=30s"; do
  sleep 5
done

template="$OPENSEARCH_ENDPOINT/_index_template/ani-logs"
status=$(request --output template.json --write-out '%{http_code}' "$template")
case "$status" in
  200) ;; # Retain Fluent Bit's mappings, pipeline and existing index settings.
  404)
    request --fail --request PUT --header 'Content-Type: application/json' \
      --data-binary @/scripts/log-index-template.json --output /dev/null "$template"
    ;;
  *) printf 'Read OpenSearch index template failed (HTTP %s).\n' "$status" >&2; exit 1 ;;
esac

policy="$OPENSEARCH_ENDPOINT/_plugins/_ism/policies/ani-logs-retention"
status=$(request --output policy.json --write-out '%{http_code}' "$policy")
case "$status" in
  200)
    # OpenSearch requires the current revision when updating an ISM policy.
    seq=$(jq -r '._seq_no' policy.json)
    term=$(jq -r '._primary_term' policy.json)
    policy="$policy?if_seq_no=$seq&if_primary_term=$term"
    ;;
  404) ;;
  *) printf 'Read OpenSearch retention policy failed (HTTP %s).\n' "$status" >&2; exit 1 ;;
esac
request --fail --request PUT --header 'Content-Type: application/json' \
  --data-binary @/scripts/log-retention-policy.json --output /dev/null "$policy"
echo 'OpenSearch initialization complete.'
