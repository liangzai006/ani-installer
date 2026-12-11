DO $$
BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'ani_app') THEN
    CREATE ROLE ani_app NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
  END IF;
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'ani_app_user') THEN
    EXECUTE format('CREATE ROLE ani_app_user LOGIN INHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS PASSWORD %L', current_setting('ani.kb_runtime_password'));
  END IF;
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'ani_migrator') THEN
    CREATE ROLE ani_migrator NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
  END IF;
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'ani_kb_migrator') THEN
    EXECUTE format('CREATE ROLE ani_kb_migrator LOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS PASSWORD %L', current_setting('ani.kb_migration_password'));
  END IF;
END $$;
GRANT ani_app TO ani_app_user;
GRANT ani_migrator TO ani_kb_migrator WITH ADMIN FALSE, INHERIT FALSE, SET TRUE;
