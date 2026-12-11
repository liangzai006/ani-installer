DO $$
BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'ani_resource_image_owner') THEN
    EXECUTE format('CREATE ROLE ani_resource_image_owner LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L', current_setting('ani.resource_image_owner_password'));
  END IF;
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'ani_resource_image_runtime') THEN
    EXECUTE format('CREATE ROLE ani_resource_image_runtime LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L', current_setting('ani.resource_image_password'));
  END IF;
END $$;
