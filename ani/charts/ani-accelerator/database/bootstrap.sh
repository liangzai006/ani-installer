#!/bin/bash
set -euo pipefail
umask 077
ATLAS_BIN=${ATLAS_BIN:-/tools/atlas}
DATABASE_FILES=${DATABASE_FILES:-/database}
DATABASE_WORK=${DATABASE_WORK:-/work}
admin=$(cat "$DATABASE_WORK/admin.dsn")
access=$(cat "$DATABASE_WORK/access.dsn")
bootstrap="file://$DATABASE_FILES/bootstrap"

exists=$(psql -X -qAt "$admin" -c "SELECT EXISTS (SELECT FROM pg_database WHERE datname='ani_accelerator')")
history=$(psql -X -qAt "$admin" -c "SELECT to_regclass('ani_accelerator_bootstrap.atlas_schema_revisions') IS NOT NULL")
if [ "$exists" = t ] && [ "$history" = t ]; then
  applied=$(psql -X -qAt "$admin" -c "SELECT EXISTS (SELECT FROM ani_accelerator_bootstrap.atlas_schema_revisions WHERE version='000002' AND applied=total)")
  if [ "$applied" = f ]; then
    # CREATE DATABASE can commit before its Atlas revision is saved.
    "$ATLAS_BIN" migrate set 000002 --url "$admin" --dir "$bootstrap" \
      --revisions-schema ani_accelerator_bootstrap
  fi
fi
"$ATLAS_BIN" migrate apply --url "$admin" --dir "$bootstrap" \
  --revisions-schema ani_accelerator_bootstrap --allow-dirty --tx-mode none
"$ATLAS_BIN" migrate apply --url "$access" --dir "file://$DATABASE_FILES/access" \
  --revisions-schema ani_accelerator_access --allow-dirty
exec /bin/bash "$DATABASE_FILES/migrate.sh"
