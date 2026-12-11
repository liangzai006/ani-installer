-- Run on a new backend with the same connection URL and options Atlas will use.
-- The file never reads or accepts the reviewed GPU or cluster payload.
BEGIN READ ONLY;
SELECT set_config('ani_atlas.expected_login', :'migration_login', true),
       set_config('ani_atlas.expected_owner', :'migration_owner', true),
       set_config('ani_atlas.expected_database', :'migration_database', true),
       set_config('ani_atlas.expected_system', :'migration_system_identifier', true);
DO $preflight$
BEGIN
  IF session_user::text IS DISTINCT FROM current_setting('ani_atlas.expected_login')
    OR current_user::text IS DISTINCT FROM current_setting('ani_atlas.expected_owner')
    OR current_database() IS DISTINCT FROM current_setting('ani_atlas.expected_database')
    OR (SELECT system_identifier::text FROM pg_control_system())
       IS DISTINCT FROM current_setting('ani_atlas.expected_system')
    OR EXISTS (
      SELECT FROM (VALUES
        ('log_min_messages','fatal'),
        ('log_min_error_statement','panic'),
        ('log_statement','none'),
        ('log_min_duration_statement','-1'),
        ('log_min_duration_sample','-1'),
        ('log_transaction_sample_rate','0'),
        ('default_transaction_isolation','serializable'),
        ('transaction_isolation','serializable'),
        ('track_activities','off')
      ) AS parameter(name, value)
      WHERE current_setting(parameter.name) IS DISTINCT FROM parameter.value
    )
    OR EXISTS (
      SELECT FROM pg_settings WHERE name='pg_stat_statements.track' AND setting <> 'none'
    ) THEN
    RAISE EXCEPTION 'ACC_MIGRATION_SESSION_PREFLIGHT_FAILED' USING ERRCODE='55000';
  END IF;
END $preflight$;
COMMIT;
