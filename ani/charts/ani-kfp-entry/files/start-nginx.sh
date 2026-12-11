#!/bin/sh
set -eu

config=${KFP_NGINX_CONFIG:-/etc/ani-kfp/nginx.conf}
tls_dir=${KFP_TLS_DIR:-/etc/kfp-tls}
interval=${KFP_TLS_CHECK_SECONDS:-30}
case "$interval" in ''|*[!0-9]*) echo 'Invalid TLS check interval' >&2; exit 1 ;; esac
if [ "$interval" -lt 1 ] || [ "$interval" -gt 300 ]; then
  echo 'Invalid TLS check interval' >&2
  exit 1
fi

tls_digest() {
  cert=$(sha256sum "$tls_dir/tls.crt") || return 1
  key=$(sha256sum "$tls_dir/tls.key") || return 1
  printf '%s\n%s\n' "$cert" "$key"
}

digest=$(tls_digest)
nginx -t -c "$config"
nginx -c "$config" -g 'daemon off;' &
nginx_pid=$!
sleeper=''
shutdown() {
  [ -z "$sleeper" ] || kill "$sleeper" 2>/dev/null || true
  kill -QUIT "$nginx_pid" 2>/dev/null || true
  wait "$nginx_pid" 2>/dev/null || true
  exit 0
}
trap shutdown TERM INT

while kill -0 "$nginx_pid" 2>/dev/null; do
  sleep "$interval" &
  sleeper=$!
  wait "$sleeper" || true
  sleeper=''
  kill -0 "$nginx_pid" 2>/dev/null || break
  if ! next_digest=$(tls_digest); then
    echo 'Cannot read KFP TLS certificate or key; will retry' >&2
    continue
  fi
  [ "$next_digest" != "$digest" ] || continue
  if nginx -t -c "$config" && kill -HUP "$nginx_pid"; then
    digest=$next_digest
    echo 'Reloaded KFP TLS certificate' >&2
  else
    echo 'KFP TLS certificate reload failed; will retry' >&2
  fi
done
set +e
wait "$nginx_pid"
status=$?
exit "$status"
