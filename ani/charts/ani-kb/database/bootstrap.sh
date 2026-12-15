#!/bin/bash
set -euo pipefail
admin=$(cat /work/admin.dsn)
exists=$(psql -X -qAt "$admin" -c "SELECT EXISTS (SELECT FROM pg_database WHERE datname='ani_kb')")
history=$(psql -X -qAt "$admin" -c "SELECT to_regclass('ani_kb_bootstrap.atlas_schema_revisions') IS NOT NULL")
if [ "$exists" = t ] && [ "$history" = t ]; then
  applied=$(psql -X -qAt "$admin" -c "SELECT EXISTS (SELECT FROM ani_kb_bootstrap.atlas_schema_revisions WHERE version='000002' AND applied=total)")
  if [ "$applied" = f ]; then
    touch /work/set-bootstrap-version
  fi
fi
