REVOKE CREATE, TEMPORARY ON DATABASE ani_accelerator FROM ani_accelerator_runtime;
REVOKE CREATE ON SCHEMA public FROM ani_accelerator_runtime;
ALTER DEFAULT PRIVILEGES FOR ROLE ani_accelerator_owner GRANT USAGE ON SCHEMAS TO ani_accelerator_runtime;
ALTER DEFAULT PRIVILEGES FOR ROLE ani_accelerator_owner GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO ani_accelerator_runtime;
ALTER DEFAULT PRIVILEGES FOR ROLE ani_accelerator_owner GRANT USAGE, SELECT ON SEQUENCES TO ani_accelerator_runtime;
ALTER DEFAULT PRIVILEGES FOR ROLE ani_accelerator_owner GRANT EXECUTE ON FUNCTIONS TO ani_accelerator_runtime;
