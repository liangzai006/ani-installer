#!/bin/sh
# BusyBox ash in the existing Hook image supports pipefail.
# shellcheck disable=SC3040
set -euo pipefail
admin=$(cat /work/admin.dsn)
access=$(cat /work/access.dsn)
bootstrap=file:///database/bootstrap
if [ -f /work/set-bootstrap-version ]; then
  /atlas migrate set 000002 --url "$admin" --dir "$bootstrap" --revisions-schema ani_kb_bootstrap
fi
/atlas migrate apply --url "$admin" --dir "$bootstrap" --revisions-schema ani_kb_bootstrap --allow-dirty --tx-mode none
/atlas migrate apply --url "$access" --dir file:///database/access --revisions-schema ani_kb_access --allow-dirty
