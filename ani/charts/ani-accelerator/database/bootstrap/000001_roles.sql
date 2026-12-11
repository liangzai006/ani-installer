DO $$
BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'ani_accelerator_owner') THEN
    CREATE ROLE ani_accelerator_owner NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS;
  END IF;
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'ani_accelerator_migrator') THEN
    EXECUTE format('CREATE ROLE ani_accelerator_migrator LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L', current_setting('ani.accelerator_owner_password'));
  END IF;
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'ani_accelerator_runtime') THEN
    EXECUTE format('CREATE ROLE ani_accelerator_runtime LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L', current_setting('ani.accelerator_runtime_password'));
  END IF;
  GRANT ani_accelerator_owner TO ani_accelerator_migrator WITH ADMIN FALSE, INHERIT FALSE, SET TRUE;
  GRANT ani_accelerator_runtime TO ani_accelerator_migrator WITH ADMIN FALSE, INHERIT FALSE, SET TRUE;
END $$;
