DO $$
BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'ani_resource_net_owner') THEN
    EXECUTE format('CREATE ROLE ani_resource_net_owner LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L', current_setting('ani.resource_net_owner_password'));
  END IF;
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'ani_resource_net_runtime') THEN
    EXECUTE format('CREATE ROLE ani_resource_net_runtime LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L', current_setting('ani.resource_net_runtime_password'));
  END IF;
END $$;
