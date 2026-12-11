REVOKE ALL ON DATABASE ani_modeldev FROM PUBLIC;
GRANT CONNECT ON DATABASE ani_modeldev TO ani_modeldev_owner, ani_modeldev_runtime;
REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO ani_modeldev_runtime;
ALTER DEFAULT PRIVILEGES FOR ROLE ani_modeldev_owner IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO ani_modeldev_runtime;
ALTER DEFAULT PRIVILEGES FOR ROLE ani_modeldev_owner IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO ani_modeldev_runtime;
