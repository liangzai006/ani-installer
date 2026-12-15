#!/bin/sh
# Component-owned RustFS initialization. All private working files are in RAM.
# BusyBox ash in the existing Hook image supports pipefail.
# shellcheck disable=SC3040
set -euo pipefail
set +x
umask 077
private=$(mktemp -d /work/s3-bootstrap.XXXXXX)
trap 'rm -rf "$private"' EXIT
cd "$private"
identity=/var/run/secrets/kubernetes.io/serviceaccount
printf 'Authorization: Bearer %s\n' "$(cat "$identity/token")" > authorization
api="https://${KUBERNETES_SERVICE_HOST}:${KUBERNETES_SERVICE_PORT_HTTPS}"
target="$api/api/v1/namespaces/$TARGET_NAMESPACE"
source="$api/api/v1/namespaces/$RUSTFS_NAMESPACE"
request() {
  curl --noproxy '*' --silent --show-error --connect-timeout 10 --max-time 30 \
    --cacert "$identity/ca.crt" --header @authorization "$@"
}
request --fail --output root.json "$source/secrets/$ROOT_SECRET"
request --fail --output source-ca.json "$source/configmaps/$CA_CONFIGMAP"
jq -ejr '.data.RUSTFS_ACCESS_KEY | @base64d | select(length > 0)' root.json > root-access
jq -ejr '.data.RUSTFS_SECRET_KEY | @base64d | select(length > 0)' root.json > root-secret
jq -er '.data["ca.crt"] | select(length > 0)' source-ca.json > ca.crt
jq -nr --arg endpoint "$S3_ENDPOINT" --arg ca "$private/ca.crt" \
  --rawfile a root-access --rawfile s root-secret '
  "schema_version = 1\n[defaults]\noutput = \"json\"\ncolor = \"never\"\nprogress = false\n[[aliases]]\nname = \"bootstrap\"\nendpoint = " + ($endpoint|@json) +
  "\naccess_key = " + ($a|@json) + "\nsecret_key = " + ($s|@json) +
  "\nregion = \"us-east-1\"\nsignature = \"v4\"\nbucket_lookup = \"path\"\nca_bundle = " + ($ca|@json) + "\ninsecure = false\nanonymous = false"' > config.toml
export RC_CONFIG_DIR="$private"
for name in $(env | sed -nE 's/^((AWS_|RC_HOST_)[A-Za-z0-9_]+)=.*/\1/p'); do unset "$name"; done
rc_run() {
  output_format=$1
  shift
  if /tools/rc --format "$output_format" --no-color --no-progress "$@" 2> rc-error; then
    return 0
  else
    rc_status=$?
    if [ "$rc_status" != 5 ]; then
      printf 'RustFS %s %s failed (exit %s).\n' "$1" "$2" "$rc_status" >&2
      jq -Rrs --rawfile ra root-access --rawfile rs root-secret --arg password "${password:-}" '
        reduce [$ra,$rs,$password][] as $secret (.;
          if $secret=="" then . else split($secret)|join("<redacted>") end)' rc-error >&2
    fi
    return "$rc_status"
  fi
}
rc() { rc_run json "$@"; }
rc_human() { rc_run human "$@"; }
random_hex() { head -c "$1" /dev/urandom | od -An -tx1 | tr -d ' \n'; }

if [ "$PROFILE" = milvus ]; then
  # The source file is mounted by the Hook at runtime.
  # shellcheck disable=SC1091
  . /scripts/configure-milvus.sh
  exit 0
fi


# Publish the service's public CA bundle with its storage preparation. These
# ConfigMaps are durable inputs, separate from the temporary Hook resources.
if [ "$PROFILE" = model ] || [ "$PROFILE" = kfp ] || [ "$PROFILE" = kb ]; then
  request --fail --output root-ca.json "$api/api/v1/namespaces/cert-manager/secrets/ani-root-ca"
  jq -jr '.data["tls.crt"]|@base64d' root-ca.json > root-ca.crt
  cat ca.crt root-ca.crt > service-ca.crt
  cat /etc/ssl/certs/ca-certificates.crt service-ca.crt > public-ca.crt
  ca_name=ani-model-public-ca
  if [ "$PROFILE" = kfp ]; then ca_name=ani-kfp-ca; fi
  if [ "$PROFILE" = kb ]; then ca_name=ani-kb-ca; fi
  jq -n --arg ns "$TARGET_NAMESPACE" --arg name "$ca_name" --rawfile ca service-ca.crt --rawfile bundle public-ca.crt '
    {apiVersion:"v1",kind:"ConfigMap",metadata:{namespace:$ns,name:$name},
     data:{"ca.crt":$ca,"ca-certificates.crt":$bundle}}' > public-ca.json
  ca_status=$(request --output existing-ca.json --write-out '%{http_code}' "$target/configmaps/$ca_name")
  case "$ca_status" in
    200)
      jq --slurpfile wanted public-ca.json '[
        {op:"test",path:"/metadata/resourceVersion",value:.metadata.resourceVersion},
        {op:"add",path:"/data",value:((.data // {})+$wanted[0].data)}]' existing-ca.json > ca-patch.json
      request --fail -X PATCH -H 'Content-Type: application/json-patch+json' --data-binary @ca-patch.json --output /dev/null "$target/configmaps/$ca_name"
      ;;
    404) request --fail -X POST -H 'Content-Type: application/json' --data-binary @public-ca.json --output /dev/null "$target/configmaps" ;;
    *) echo "Read storage CA failed (HTTP $ca_status)." >&2; exit 1 ;;
  esac
fi

# Extend the legacy Model account's inline read grant on the same bucket.
update_model_account_policy() {
  inline_policy='select(.impliedPolicy == false) | .policy | fromjson'
  jq -eS "$inline_policy" account.json > current-inline.json
  jq -eS '
    def as_list: if type == "array" then . else [.] end;
    def model_read:
      (.Resource | as_list) as $resources |
      .Effect == "Allow" and any($resources[]; startswith("arn:aws:s3:::ani-models/"))
      and all($resources[]; . == "arn:aws:s3:::ani-models" or startswith("arn:aws:s3:::ani-models/"))
      and (.Action | as_list | index("s3:GetObject") != null);
    . as $original |
    if any(.Statement[]; model_read) then
      (.Statement[] | select(model_read) | .Action) |=
        if (as_list | index("s3:GetObjectVersion")) == null then as_list + ["s3:GetObjectVersion"] else . end
    else error("Custom Model account policy: add version reads within the existing object scope.") end |
    if . != $original and any(.Statement[]; .Effect != "Allow" or has("NotAction") or has("NotResource"))
    then error("Custom Model account restrictions: review the version-read permission before upgrading.") else . end
  ' current-inline.json > wanted-inline.json
  if ! cmp -s current-inline.json wanted-inline.json; then
    rc admin service-account update bootstrap "$access" --policy wanted-inline.json > result.json
    rc admin access-key info bootstrap "$access" > account.json
    jq -eS "$inline_policy" account.json > observed-inline.json
    jq -e --slurpfile wanted wanted-inline.json '
      def sorted: .Statement |= (map(.Action |= (if type == "array" then sort else [.] end)
        | .Resource |= (if type == "array" then sort else [.] end)) | sort);
      sorted == ($wanted[0] | sorted)' observed-inline.json >/dev/null
  fi
}

# Existing KK3 installations use restricted service accounts. Reuse those
# identities; new installations follow the shared Chart's IAM-user profiles.
service_account_binding() {
  binding_bucket=$1 binding_policy=$2
  rc bucket list bootstrap/ > buckets.json
  if ! jq -e --arg bucket "$binding_bucket" 'any(.items[];.key==$bucket)' buckets.json >/dev/null; then
    rc bucket create "bootstrap/$binding_bucket" > result.json
  fi
  account_status=0
  rc admin access-key info bootstrap "$access" > account.json || account_status=$?
  case "$account_status" in
    0) if [ "$PROFILE" = model ]; then update_model_account_policy; fi ;;
    5) rc admin service-account create bootstrap "$access" "$password" --policy "$binding_policy" > result.json ;;
    *) exit "$account_status" ;;
  esac
}

# Persist credentials before creating an IAM user, so failed Hooks reuse the
# same password. Legacy workdir credentials are imported by the native caller.
credentials() {
  secret_name=$1 prefix=$2 format=$3
  status=$(request --output "$secret_name.json" --write-out '%{http_code}' "$target/secrets/$secret_name")
  case "$status" in
    200) ;;
    404)
      access="$prefix$(random_hex "$4")"
      password=$(random_hex 32)
      jq -n --arg name "$secret_name" --arg ns "$TARGET_NAMESPACE" --arg access "$access" --arg password "$password" --arg format "$format" '
        {apiVersion:"v1",kind:"Secret",type:"Opaque",metadata:{name:$name,namespace:$ns},
         data:(if $format=="model" then {ANI_MINIO_ACCESS_KEY:($access|@base64),ANI_MINIO_SECRET_KEY:($password|@base64)}
           elif $format=="kfp" then {accesskey:($access|@base64),secretkey:($password|@base64)}
           elif $format=="kb" then {RUSTFS_ACCESS_KEY:($access|@base64),RUSTFS_SECRET_KEY:($password|@base64)}
           elif $format=="owner" then {"credentials.json":({access_key_id:$access,secret_access_key:$password}|tojson|@base64)}
           else {access_key:($access|@base64),secret_key:($password|@base64)} end)}' > wanted.json
      status=$(request -X POST -H 'Content-Type: application/json' --data-binary @wanted.json \
        --output created.json --write-out '%{http_code}' "$target/secrets")
      case "$status" in 201|409) ;; *) echo "Create $secret_name failed (HTTP $status)." >&2; exit 1 ;; esac
      request --fail --output "$secret_name.json" "$target/secrets/$secret_name"
      ;;
    *) echo "Read $secret_name failed (HTTP $status)." >&2; exit 1 ;;
  esac
  jq -er --arg format "$format" '
    if $format=="model" then .data.ANI_MINIO_ACCESS_KEY|@base64d
    elif $format=="kfp" then .data.accesskey|@base64d
    elif $format=="kb" then .data.RUSTFS_ACCESS_KEY|@base64d
    elif $format=="owner" then .data["credentials.json"]|@base64d|fromjson|.access_key_id
    else .data.access_key|@base64d end | select(type=="string" and length>0)' "$secret_name.json" > access
  jq -er --arg format "$format" '
    if $format=="model" then .data.ANI_MINIO_SECRET_KEY|@base64d
    elif $format=="kfp" then .data.secretkey|@base64d
    elif $format=="kb" then .data.RUSTFS_SECRET_KEY|@base64d
    elif $format=="owner" then .data["credentials.json"]|@base64d|fromjson|.secret_access_key
    else .data.secret_key|@base64d end | select(type=="string" and length>0)' "$secret_name.json" > password
  access=$(cat access)
  password=$(cat password)
  legacy=$(jq -r '(.metadata.annotations["kubekey.kubesphere.io/rustfs-binding"] // "") != ""' "$secret_name.json")
}

if [ "$PROFILE" = kb ]; then
  credentials ani-kb-rustfs kb kb 9
  rc bucket list bootstrap/ > buckets.json
  if ! jq -e 'any(.items[]; .key=="ani-kb-docs")' buckets.json >/dev/null; then
    rc bucket create bootstrap/ani-kb-docs > result.json
  fi
  rc admin policy create bootstrap ani-kb-docs /scripts/kb-policy.json > result.json
  user_status=0
  rc admin user info bootstrap "$access" > user.json || user_status=$?
  case "$user_status" in
    5) rc admin user add bootstrap "$access" "$password" > result.json ;;
    0) ;;
    *) exit "$user_status" ;;
  esac
  if [ "$user_status" = 5 ] || ! jq -e '(.policies // [])|index("ani-kb-docs")!=null' user.json >/dev/null; then
    rc admin policy attach bootstrap ani-kb-docs --user "$access" > result.json
  fi
  if [ -n "$CONSOLE_URL" ]; then rc bucket cors set bootstrap/ani-kb-docs /scripts/model-cors.xml > result.json; fi
  echo 'KB bucket and identity configured.'
  exit 0
fi

if [ "$PROFILE" = kfp ]; then
  credentials ani-kfp-control-s3 kp kfp 9
  if [ "$legacy" = true ]; then
    service_account_binding ani-kfp-control /scripts/kfp-policy.json
    exit 0
  fi
  user_status=0
  rc admin user info bootstrap "$access" > user.json || user_status=$?
  case "$user_status" in 0|5) ;; *) exit "$user_status" ;; esac
  # Policy absence is determined by a successful list, not a failed info call.
  rc admin policy ls bootstrap > policies.json
  rc bucket list bootstrap/ > buckets.json
  if ! jq -e 'any(.items[]; .key=="ani-kfp-control")' buckets.json >/dev/null; then
    rc bucket create bootstrap/ani-kfp-control > result.json
  fi
  if ! jq -e '.policies|index("ani-kfp-control")!=null' policies.json >/dev/null; then
    rc admin policy create bootstrap ani-kfp-control /scripts/kfp-policy.json > result.json
  fi
  if [ "$user_status" = 5 ]; then rc admin user add bootstrap "$access" "$password" > result.json; fi
  if [ "$user_status" = 5 ] || ! jq -e '(.policies // [])|index("ani-kfp-control")!=null' user.json >/dev/null; then
    rc admin policy attach bootstrap ani-kfp-control --user "$access" > result.json
  fi
  echo 'KFP control bucket and identity configured.'
  exit 0
fi

if [ "$PROFILE" = model ]; then
  credentials ani-model-minio am model 9
  if [ "$legacy" = true ]; then
    rc admin policy create bootstrap ani-models /scripts/model-policy.json > result.json
    service_account_binding ani-models /scripts/model-policy.json
    if [ -n "$CONSOLE_URL" ]; then rc bucket cors set bootstrap/ani-models /scripts/model-cors.xml > result.json; fi
    if [ "$MODEL_VERSIONING" = true ]; then rc bucket version enable bootstrap/ani-models > result.json; fi
    exit 0
  fi
  policy=ani-model-ani-models
  rc admin policy ls bootstrap > policies.json
  jq -e '.policies|type=="array" and all(.[];type=="string")' policies.json >/dev/null
  rc bucket list bootstrap/ > buckets.json
  jq -e '.truncated==false and (.items|type=="array")' buckets.json >/dev/null
  user_status=0
  rc admin user info bootstrap "$access" > user.json || user_status=$?
  case "$user_status" in 0|5) ;; *) exit "$user_status" ;; esac
  policy_exists=$(jq -r --arg policy "$policy" '.policies|index($policy)!=null' policies.json)
  bucket_exists=$(jq -r 'any(.items[]; .key=="ani-models")' buckets.json)
  fingerprint=$(printf '%s\0%s\0%s\0%s' "$access" "$password" "$RUSTFS_NAMESPACE" "$RUSTFS_SERVICE" | sha256sum | cut -d' ' -f1)
  recorded=$(jq -r '.metadata.annotations["ani.io/model-s3-bootstrap"] // ""' ani-model-minio.json)
  if [ -n "$recorded" ]; then
    [ "$recorded" = "$fingerprint" ] || { echo 'Model S3 initialization identity differs from recorded state.' >&2; exit 1; }
  else
    if [ "$user_status" != 5 ] || [ "$policy_exists" != false ] || [ "$bucket_exists" != false ]; then
      echo 'Existing Model S3 resources have no matching initialization state.' >&2; exit 1;
    fi
    jq --arg state "$fingerprint" '[
      {op:"test",path:"/metadata/resourceVersion",value:.metadata.resourceVersion},
      {op:"add",path:"/metadata/annotations",value:((.metadata.annotations // {})+{"ani.io/model-s3-bootstrap":$state})}
    ]' ani-model-minio.json > state-patch.json
    request --fail -X PATCH -H 'Content-Type: application/json-patch+json' --data-binary @state-patch.json \
      --output saved.json "$target/secrets/ani-model-minio"
  fi
  normalize='def canonical: {Version,Statement:[.Statement[]|del(.Sid)|.Action=(.Action|if type=="string" then [.] else . end|sort)|.Resource=(.Resource|if type=="string" then [.] else . end|sort)]|sort_by(tojson)}; '
  if [ "$user_status" = 0 ]; then
    jq -e --arg a "$access" --arg p "$policy" '.accessKey==$a and .status=="enabled" and ((.memberOf // [])|length)==0 and ((.policies // [])==[] or .policies==[$p])' user.json >/dev/null
  fi
  if [ "$bucket_exists" = false ]; then rc bucket create bootstrap/ani-models > result.json; fi
  rc admin policy create bootstrap "$policy" /scripts/model-policy.json > result.json
  if [ "$user_status" = 5 ]; then rc admin user add bootstrap "$access" "$password" > result.json; fi
  if [ "$user_status" = 5 ] || ! jq -e --arg p "$policy" '(.policies // [])|index($p)!=null' user.json >/dev/null; then
    rc admin policy attach bootstrap "$policy" --user "$access" > result.json
  fi
  rc admin user info bootstrap "$access" > user.json
  jq -e --arg a "$access" --arg p "$policy" '.accessKey==$a and .status=="enabled" and ((.memberOf // [])|length)==0 and .policies==[$p]' user.json >/dev/null
  rc admin policy info bootstrap "$policy" > observed-policy.json
  jq -S "$normalize canonical" /scripts/model-policy.json > expected-policy.json
  jq -eS "$normalize .policy|(.policy // .)|canonical" observed-policy.json > actual-policy.json
  cmp -s expected-policy.json actual-policy.json || { echo 'Persisted Model bucket policy differs.' >&2; exit 1; }
  if [ -n "$CONSOLE_URL" ]; then rc bucket cors set bootstrap/ani-models /scripts/model-cors.xml > result.json; fi
  if [ "$MODEL_VERSIONING" = true ]; then rc bucket version enable bootstrap/ani-models > result.json; fi
  echo 'Model bucket, identity and CORS configured.'
  exit 0
fi

# Keep the original KFP artifact and ModelDev STS owner scopes separate.
owner_status=$(request --output previous-owner.json --write-out '%{http_code}' "$target/secrets/ani-modeldev-storage")
case "$owner_status" in
 200)
  previous_identity=$(jq -r '.metadata.annotations["kubekey.kubesphere.io/modeldev-storage"] // ""' previous-owner.json)
  if [ -n "$previous_identity" ]; then INSTALLATION_ID=${previous_identity%%:*}; fi
  ;;
 404) ;;
 *) echo "Read ModelDev storage identity failed (HTTP $owner_status)." >&2; exit 1 ;;
esac
suffix=$(printf '%s' "$INSTALLATION_ID" | tr -d '-')
bucket="ani-md-artifacts-$suffix"
policy=$bucket
credentials ani-modeldev-artifacts mda artifact 8
rc bucket list bootstrap/ > buckets.json
if ! jq -e --arg bucket "$bucket" 'any(.items[]; .key==$bucket)' buckets.json >/dev/null; then
  rc bucket create "bootstrap/$bucket" > result.json
fi
jq -n --arg bucket "$bucket" '{Version:"2012-10-17",Statement:[
  {Effect:"Allow",Action:["s3:GetBucketLocation","s3:ListBucket","s3:ListBucketVersions"],Resource:["arn:aws:s3:::"+$bucket]},
  {Effect:"Allow",Action:["s3:GetObject","s3:GetObjectVersion","s3:PutObject","s3:DeleteObject","s3:DeleteObjectVersion","s3:AbortMultipartUpload","s3:ListMultipartUploadParts"],Resource:["arn:aws:s3:::"+$bucket+"/artifacts/*"]}]}' > policy.json
rc admin policy create bootstrap "$policy" policy.json > result.json
user_status=0
rc admin user info bootstrap "$access" > user.json || user_status=$?
case "$user_status" in
  5) rc admin user add bootstrap "$access" "$password" > result.json ;;
  0) ;;
  *) exit "$user_status" ;;
esac
if [ "$user_status" = 5 ] || ! jq -e --arg policy "$policy" '(.policies // [])|index($policy)!=null' user.json >/dev/null; then
  rc admin policy attach bootstrap "$policy" --user "$access" > result.json
fi
rc admin policy info bootstrap "$policy" > observed-policy.json
rc admin user info bootstrap "$access" > observed-user.json
jq -n --arg bucket "$bucket" --arg policy "$policy" --slurpfile document observed-policy.json --slurpfile user observed-user.json \
  '{bucket:$bucket,policy_name:$policy,policy:($document[0].policy|(.policy // .)),identity_status:$user[0].status,identity_policies:$user[0].policies}' > evidence.json
evidence=$(sha256sum evidence.json | cut -d' ' -f1)
jq -n --arg bucket "$bucket" --arg evidence "$evidence" '{bucket:$bucket,isolation_evidence_sha256:$evidence}' > artifact-storage.json

input_bucket="ani-md-input-$suffix"
output_bucket="ani-md-output-$suffix"
policy="ani-md-owner-$suffix"
credentials ani-modeldev-storage mdo owner 8
rc bucket list bootstrap/ > buckets.json
for item in "$input_bucket" "$output_bucket"; do
  if ! jq -e --arg bucket "$item" 'any(.items[]; .key==$bucket)' buckets.json >/dev/null; then
    rc bucket create "bootstrap/$item" > result.json
  fi
  rc bucket version enable "bootstrap/$item" > result.json
done
# Adding ModelDev to an existing Model installation must also enable model
# versions. On a fresh staged install, Model's later Hook handles its own bucket.
if jq -e 'any(.items[]; .key=="ani-models")' buckets.json >/dev/null; then
  rc bucket version enable bootstrap/ani-models > result.json
fi
jq -n --arg input "$input_bucket" --arg output "$output_bucket" --arg artifact "$bucket" '{Version:"2012-10-17",Statement:[
  {Effect:"Allow",Action:["s3:ListBucket","s3:ListBucketVersions","s3:ListBucketMultipartUploads"],Resource:["arn:aws:s3:::"+$input],Condition:{StringLike:{"s3:prefix":["inputs/*"]}}},
  {Effect:"Allow",Action:["s3:ListBucket","s3:ListBucketVersions","s3:ListBucketMultipartUploads"],Resource:["arn:aws:s3:::"+$output],Condition:{StringLike:{"s3:prefix":["executions/*"]}}},
  {Effect:"Allow",Action:["s3:ListBucket","s3:ListBucketVersions","s3:ListBucketMultipartUploads"],Resource:["arn:aws:s3:::"+$artifact],Condition:{StringLike:{"s3:prefix":["artifacts/*"]}}},
  {Effect:"Allow",Action:["s3:GetObject","s3:GetObjectVersion"],Resource:["arn:aws:s3:::ani-models/*"]},
  {Effect:"Allow",Action:["s3:PutObject"],Resource:["arn:aws:s3:::"+$input+"/inputs/*/datasets/*/imports/*/attempts/*/data.json","arn:aws:s3:::"+$input+"/inputs/*/datasets/*/imports/*/attempts/*/result.json"]},
  {Effect:"Allow",Action:["s3:GetObject","s3:GetObjectVersion","s3:DeleteObject","s3:DeleteObjectVersion","s3:AbortMultipartUpload"],Resource:["arn:aws:s3:::"+$input+"/inputs/*","arn:aws:s3:::"+$artifact+"/artifacts/*"]},
  {Effect:"Allow",Action:["s3:GetObject","s3:GetObjectVersion","s3:PutObject","s3:DeleteObject","s3:DeleteObjectVersion","s3:AbortMultipartUpload"],Resource:["arn:aws:s3:::"+$output+"/executions/*"]}]}' > policy.json
rc admin policy create bootstrap "$policy" policy.json > result.json
user_status=0
rc admin user info bootstrap "$access" > user.json || user_status=$?
case "$user_status" in
  5) rc admin user add bootstrap "$access" "$password" > result.json ;;
  0) ;;
  *) exit "$user_status" ;;
esac
if [ "$user_status" = 5 ] || ! jq -e --arg policy "$policy" '(.policies // [])|index($policy)!=null' user.json >/dev/null; then
  rc admin policy attach bootstrap "$policy" --user "$access" > result.json
fi
jq -n --arg input "$input_bucket" --arg output "$output_bucket" \
  '{connection_id:"modeldev-rustfs",credential_reference:"modeldev:storage-owner",input_bucket:$input,publication_bucket:$output,model_bucket:"ani-models"}' > business-storage.json

# These are public facts required by the existing platform compiler, not keys.
jq -n --arg name "$RESULT_CONFIGMAP" --arg ns "$TARGET_NAMESPACE" \
  --rawfile artifact artifact-storage.json --rawfile storage business-storage.json '
  {apiVersion:"v1",kind:"ConfigMap",metadata:{name:$name,namespace:$ns},
   data:{"artifact-storage.json":$artifact,"business-storage.json":$storage}}' > facts.json
status=$(request --output existing-facts.json --write-out '%{http_code}' "$target/configmaps/$RESULT_CONFIGMAP")
case "$status" in
  200)
    jq --slurpfile facts facts.json '[
      {op:"test",path:"/metadata/resourceVersion",value:.metadata.resourceVersion},
      {op:"add",path:"/data",value:((.data // {})+$facts[0].data)}]' existing-facts.json > patch.json
    request --fail -X PATCH -H 'Content-Type: application/json-patch+json' --data-binary @patch.json \
      --output saved.json "$target/configmaps/$RESULT_CONFIGMAP"
    ;;
  404)
    request --fail -X POST -H 'Content-Type: application/json' --data-binary @facts.json --output saved.json "$target/configmaps"
    ;;
  *) echo "Read ModelDev storage facts failed (HTTP $status)." >&2; exit 1 ;;
esac
echo 'ModelDev buckets, identities and platform storage facts configured.'
