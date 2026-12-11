-- The migration owner owns the database and the instance/compute schemas.
-- psql quotes runtime_role as an identifier and literal where appropriate.
BEGIN;
REVOKE ALL ON SCHEMA instance FROM :"runtime_role";
REVOKE ALL ON ALL TABLES IN SCHEMA instance FROM :"runtime_role";
REVOKE ALL ON ALL SEQUENCES IN SCHEMA instance FROM :"runtime_role";
ALTER DEFAULT PRIVILEGES IN SCHEMA instance REVOKE ALL ON TABLES FROM :"runtime_role";
ALTER DEFAULT PRIVILEGES IN SCHEMA instance REVOKE ALL ON SEQUENCES FROM :"runtime_role";
REVOKE ALL ON SCHEMA public FROM :"runtime_role";
SELECT format('REVOKE CREATE,TEMP ON DATABASE %I FROM %I', current_database(), :'runtime_role') \gexec
SELECT set_config('ani.compute_runtime_role', :'runtime_role', false);
DO $$
DECLARE runtime_role text := current_setting('ani.compute_runtime_role');
BEGIN
IF EXISTS(SELECT 1 FROM pg_roles r WHERE r.rolname=runtime_role AND
  (r.rolsuper OR r.rolcreatedb OR r.rolcreaterole OR r.rolbypassrls OR r.rolreplication OR EXISTS(SELECT 1 FROM pg_auth_members WHERE member=r.oid)))
OR has_schema_privilege(runtime_role,'instance','USAGE') OR has_schema_privilege(runtime_role,'compute','CREATE')
OR NOT has_schema_privilege(runtime_role,'compute','USAGE')
OR NOT (has_table_privilege(runtime_role,'compute.presets','SELECT')
  AND has_table_privilege(runtime_role,'compute.presets','INSERT')
  AND has_table_privilege(runtime_role,'compute.presets','UPDATE')
  AND has_table_privilege(runtime_role,'compute.presets','DELETE'))
OR has_table_privilege(runtime_role,'atlas_res_compute.atlas_schema_revisions','INSERT,UPDATE,DELETE,TRUNCATE')
OR has_database_privilege(runtime_role,current_database(),'CREATE') OR has_database_privilege(runtime_role,current_database(),'TEMP')
THEN RAISE EXCEPTION 'Resource runtime privilege verification failed'; END IF;
END $$;
COMMIT;
