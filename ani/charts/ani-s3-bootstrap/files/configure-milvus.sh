#!/bin/sh
# BusyBox ash in the existing Hook image supports pipefail.
# shellcheck disable=SC3040
set -euo pipefail
# Sourced by configure.sh: retain the original Milvus service-account binding.
# target and private are supplied by the calling configure.sh.
# shellcheck disable=SC2154
status=$(request --output existing-secret.json --write-out '%{http_code}' "$target/secrets/$MILVUS_SECRET")
legacy=false
if [ "$status" = 200 ]; then
  legacy=$(jq -r '(.metadata.annotations["kubekey.kubesphere.io/rustfs-binding"] // "") != ""' existing-secret.json)
fi
access=ani-milvus-app
root_access=$(cat root-access)
root_secret=$(cat root-secret)
if [ "$legacy" = true ]; then
  access=$(jq -er '.data.AWS_ACCESS_KEY_ID|@base64d' existing-secret.json)
  password=$(jq -er '.data.AWS_SECRET_ACCESS_KEY|@base64d' existing-secret.json)
else
# Normalize the key to one SHA-256 block, as the original HMAC implementation does.
# HMAC(K, M) = SHA256((K xor opad) || SHA256((K xor ipad) || M)).
# Use the tool image's existing SHA utilities; retain the original 40 hex characters.
printf '%s' "$root_secret" > hmac-key
key_length=$(wc -c < hmac-key)
if [ "$key_length" -gt 64 ]; then
  sha256sum hmac-key | cut -d' ' -f1 | xxd -r -p > hmac-key.sha256
  mv hmac-key.sha256 hmac-key
  key_length=32
fi
head -c "$((64 - key_length))" /dev/zero >> hmac-key
hmac_pad() {
  od -An -v -tu1 hmac-key | tr -s '[:space:]' '\n' |
    while IFS= read -r byte; do
      [ -z "$byte" ] || printf '%b' "\\0$(printf '%03o' "$((byte ^ $1))")"
    done
}
{ hmac_pad 54; printf 'ani-rustfs-milvus-v1:%s' "$MILVUS_OWNER"; } |
  sha256sum | cut -d' ' -f1 | xxd -r -p > inner-hash
password=$({ hmac_pad 92; cat inner-hash; } | sha256sum | cut -c1-40)
fi
printf '%s' "$password" > app-secret

# Preserve the marker's key order, ASCII escaping and absence of a newline.
jq -acnj --arg owner "$MILVUS_OWNER" --arg bucket "$MILVUS_BUCKET" --arg root_path "$MILVUS_ROOT_PATH" \
  '{schema:1,owner:$owner,provider:"rustfs",bucket:$bucket,rootPath:$root_path}' > owner.json
jq -acnj --arg bucket "$MILVUS_BUCKET" --arg root_path "$MILVUS_ROOT_PATH" '{
  Version:"2012-10-17",Statement:[
    {Effect:"Allow",Action:["s3:GetBucketLocation","s3:ListBucket","s3:ListBucketMultipartUploads"],Resource:["arn:aws:s3:::"+$bucket]},
    {Effect:"Allow",Action:["s3:GetObject","s3:PutObject","s3:DeleteObject","s3:AbortMultipartUpload","s3:ListMultipartUploadParts"],Resource:["arn:aws:s3:::"+$bucket+"/"+$root_path+"/*"]}]}' > policy.json

case "$status" in
  200)
    if [ "$legacy" != true ]; then
    jq -e --arg owner "$MILVUS_OWNER" --arg access "$access" --arg password "$password" '
      .type=="Opaque" and .metadata.labels["ani.io/managed-by"]==$owner and
      (.data.AWS_ACCESS_KEY_ID|@base64d)==$access and
      (.data.AWS_SECRET_ACCESS_KEY|@base64d)==$password' existing-secret.json >/dev/null || {
      echo 'Existing Milvus Secret differs from the retained binding.' >&2; exit 1;
    }
    fi
    ;;
  404) ;;
  *) echo "Read Milvus Secret failed (HTTP $status)." >&2; exit 1 ;;
esac
secret_status=$status
# shellcheck disable=SC2154
jq -nr --arg endpoint "$S3_ENDPOINT" --arg ca "$private/ca.crt" --arg access "$access" --arg password "$password" '
  "\n[[aliases]]\nname = \"app\"\nendpoint = " + ($endpoint|@json) +
  "\naccess_key = " + ($access|@json) + "\nsecret_key = " + ($password|@json) +
  "\nregion = \"us-east-1\"\nsignature = \"v4\"\nbucket_lookup = \"path\"\nca_bundle = " + ($ca|@json) + "\ninsecure = false\nanonymous = false"' >> config.toml
rc bucket list bootstrap/ > buckets.json
bucket_exists=$(jq -erj --arg bucket "$MILVUS_BUCKET" '.items |
  if type=="array" and all(.[];.key|type=="string")
  then any(.[];.key==$bucket)|tostring else error("invalid RustFS bucket listing") end' buckets.json)
account_status=0
rc admin access-key info bootstrap "$access" > account.json || account_status=$?
case "$account_status" in 0|5) ;; *) exit "$account_status" ;; esac
marker_missing=false
if [ "$bucket_exists" = true ]; then
  if [ "$legacy" != true ]; then
    # object show emits the original bytes; do not wrap the marker in JSON output.
    if rc_human object show "bootstrap/$MILVUS_BUCKET/ani-installer/owner.json" > observed-owner.json; then
      cmp -s owner.json observed-owner.json || { echo 'Existing Milvus bucket binding differs.' >&2; exit 1; }
    elif [ "$?" -eq 5 ]; then
      # Resume when bucket creation succeeded but marker upload did not.
      marker_missing=true
    else
      echo 'Read Milvus bucket initialization marker failed.' >&2
      jq -Rrs --rawfile ra root-access --rawfile rs root-secret --arg password "$password" '
        reduce [$ra,$rs,$password][] as $secret (.;
          if $secret=="" then . else split($secret)|join("<redacted>") end)' rc-error >&2
      exit 1
    fi
  fi
elif [ "$account_status" = 0 ] || [ "$secret_status" = 200 ]; then
  echo 'Milvus identity exists but its owned bucket is missing.' >&2; exit 1
fi
check_account() {
  jq -e --arg access "$access" --arg parent "$root_access" --slurpfile policy policy.json '
    .accessKey==$access and .parentUser==$parent and .userType=="Service Account" and
    .accountStatus=="on" and .impliedPolicy==false and (.policy|fromjson)==$policy[0]' account.json >/dev/null || {
    echo 'Milvus service account identity, status or policy differs.' >&2; exit 1;
  }
}
if [ "$account_status" = 0 ]; then
  check_account
  rc bucket list "app/$MILVUS_BUCKET/$MILVUS_ROOT_PATH/" > app-list.json
elif [ "$secret_status" = 200 ] && [ "$legacy" != true ]; then
  echo 'Milvus Secret exists without its service account.' >&2; exit 1
fi
if [ "$bucket_exists" = false ]; then
  rc bucket create "bootstrap/$MILVUS_BUCKET" --region us-east-1 > result.json
  marker_missing=true
fi
if [ "$marker_missing" = true ]; then
  rc_human put owner.json "bootstrap/$MILVUS_BUCKET/ani-installer/owner.json" --overwrite=false > marker-upload.log
fi
if [ "$account_status" = 5 ]; then
  rc admin service-account create bootstrap "$access" "$password" --policy policy.json --name ani-milvus-app > created-account.json
  jq -e --arg access "$access" --arg password "$password" \
    '.success==true and .access_key==$access and .secret_key==$password' created-account.json >/dev/null
fi
rc admin access-key info bootstrap "$access" > account.json
check_account
rc bucket list "app/$MILVUS_BUCKET/$MILVUS_ROOT_PATH/" > app-list.json
if [ "$secret_status" = 404 ]; then
  jq -n --arg name "$MILVUS_SECRET" --arg ns "$TARGET_NAMESPACE" --arg owner "$MILVUS_OWNER" --arg access "$access" --arg password "$password" '
    {apiVersion:"v1",kind:"Secret",type:"Opaque",metadata:{name:$name,namespace:$ns,labels:{"ani.io/managed-by":$owner}},
     data:{AWS_ACCESS_KEY_ID:($access|@base64),AWS_SECRET_ACCESS_KEY:($password|@base64)}}' > wanted-secret.json
  status=$(request -X POST -H 'Content-Type: application/json' --data-binary @wanted-secret.json --output created-secret.json \
    --write-out '%{http_code}' "$target/secrets")
  case "$status" in
    201) ;;
    409)
      request --fail --output saved-secret.json "$target/secrets/$MILVUS_SECRET"
      jq -e --slurpfile wanted wanted-secret.json \
        '.type==$wanted[0].type and .metadata.labels["ani.io/managed-by"]==$wanted[0].metadata.labels["ani.io/managed-by"] and
         .data.AWS_ACCESS_KEY_ID==$wanted[0].data.AWS_ACCESS_KEY_ID and .data.AWS_SECRET_ACCESS_KEY==$wanted[0].data.AWS_SECRET_ACCESS_KEY' saved-secret.json >/dev/null
      ;;
    *) echo "Create Milvus Secret failed (HTTP $status)." >&2; exit 1 ;;
  esac
fi
echo "Milvus RustFS binding configured: bucket=$MILVUS_BUCKET rootPath=$MILVUS_ROOT_PATH."
