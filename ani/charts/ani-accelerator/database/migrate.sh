#!/bin/bash
# Apply the complete ACC migration directory supplied by the business image.
set -euo pipefail
umask 077
cd /work
admin=$(cat access.dsn)
ATLAS_DATABASE_URL=$(cat migration.dsn)
export ATLAS_DATABASE_URL
export ATLAS_RUNTIME_ROLE=ani_accelerator_runtime
export ATLAS_ACC_GPU_CONTRACT_INPUT_FILE=/database/inputs/gpu.json
export ATLAS_ACC_CLUSTER_IDENTITY_INPUT_FILE=/database/inputs/cluster.json
export ATLAS_NO_UPDATE_NOTIFIER=1
export PGPASSFILE=/work/migration.pgpass

# Preserve the existing migration LOGIN's database-specific session settings.
psql -XqAt "$admin" -v ON_ERROR_STOP=1 <<'SQL'
\o restore-session.sql
WITH parameters(name) AS (
  VALUES ('log_min_messages'), ('log_min_error_statement'), ('log_statement'),
    ('log_min_duration_statement'), ('log_min_duration_sample'),
    ('log_transaction_sample_rate'), ('default_transaction_isolation'), ('track_activities')
  UNION SELECT name FROM pg_settings WHERE name='pg_stat_statements.track'
), overrides AS (
  SELECT split_part(setting,'=',1) AS name, substring(setting FROM position('=' IN setting)+1) AS value
  FROM pg_db_role_setting, unnest(setconfig) AS setting
  WHERE setrole=(SELECT oid FROM pg_roles WHERE rolname='ani_accelerator_migrator')
    AND setdatabase=(SELECT oid FROM pg_database WHERE datname=current_database())
)
SELECT CASE WHEN overrides.name IS NULL
  THEN format('ALTER ROLE ani_accelerator_migrator IN DATABASE ani_accelerator RESET %I;', parameters.name)
  ELSE format('ALTER ROLE ani_accelerator_migrator IN DATABASE ani_accelerator SET %I TO %L;', parameters.name, overrides.value)
  END FROM parameters LEFT JOIN overrides USING (name);
\o migration-window.sql
WITH parameters(name,value) AS (
  VALUES ('log_min_messages','fatal'), ('log_min_error_statement','panic'), ('log_statement','none'),
    ('log_min_duration_statement','-1'), ('log_min_duration_sample','-1'),
    ('log_transaction_sample_rate','0'), ('default_transaction_isolation','serializable'), ('track_activities','off')
  UNION SELECT name,'none' FROM pg_settings WHERE name='pg_stat_statements.track'
)
SELECT format('ALTER ROLE ani_accelerator_migrator IN DATABASE ani_accelerator SET %I TO %L;', name,value) FROM parameters;
\o
SQL

restore_session() {
  result=$?
  trap - 0
  restored=0
  psql -Xq "$admin" -v ON_ERROR_STOP=1 -f /work/restore-session.sql || restored=$?
  if [ "$result" -ne 0 ]; then exit "$result"; fi
  exit "$restored"
}
trap restore_session 0
trap 'exit 130' 2
trap 'exit 143' 15
psql -Xq "$admin" -v ON_ERROR_STOP=1 -f /work/migration-window.sql
system_identifier=$(psql -XqAt "$admin" -v ON_ERROR_STOP=1 -c 'SELECT system_identifier FROM pg_control_system()')

cd /materials/phase2
diagnostic=/work/migration.diagnostic
result=0
/tools/atlas migrate validate --dir file://migrations > /dev/null 2> "$diagnostic" || result=$?
if [ "$result" -eq 0 ]; then
  psql -Xq --no-password "$ATLAS_DATABASE_URL" -v ON_ERROR_STOP=1 \
    -v migration_login=ani_accelerator_migrator -v migration_owner=ani_accelerator_owner \
    -v migration_database=ani_accelerator -v migration_system_identifier="$system_identifier" \
    -f /database/migration-preflight.sql > /dev/null 2>> "$diagnostic" || result=$?
fi
if [ "$result" -eq 0 ]; then
  /tools/atlas migrate apply --config file:///materials/atlas.hcl --env app --tx-mode file --allow-dirty \
    --format '{{ printf "from=%s target=%s\n" .Current .Target }}{{ range .Applied }}{{ printf "version=%s\n" .Version }}{{ end }}{{ if .Error }}{{ printf "result=failed reason=DATABASE_EXECUTION_FAILED\n" }}{{ else }}{{ printf "result=completed\n" }}{{ end }}' \
    2>> "$diagnostic" || result=$?
fi
if [ "$result" -ne 0 ]; then
  printf 'ACC migration failed (exit %s); details: %s\n' "$result" "$diagnostic" >&2
  exit "$result"
fi
