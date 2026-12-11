DO $$
BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'ani_modeldev_owner') THEN
    EXECUTE format('CREATE ROLE ani_modeldev_owner LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L', current_setting('ani.modeldev_owner_password'));
  END IF;
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'ani_modeldev_runtime') THEN
    EXECUTE format('CREATE ROLE ani_modeldev_runtime LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L', current_setting('ani.modeldev_runtime_password'));
  END IF;
END $$;
