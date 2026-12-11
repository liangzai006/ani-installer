REVOKE ALL ON DATABASE ani_accelerator FROM PUBLIC;
GRANT CONNECT ON DATABASE ani_accelerator TO ani_accelerator_owner, ani_accelerator_migrator, ani_accelerator_runtime;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
