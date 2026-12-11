REVOKE ALL ON DATABASE ani_inference FROM PUBLIC;
GRANT CONNECT ON DATABASE ani_inference TO ani_inference_owner, ani_inference_runtime;
REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO ani_inference_runtime;
ALTER DEFAULT PRIVILEGES FOR ROLE ani_inference_owner IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO ani_inference_runtime;
ALTER DEFAULT PRIVILEGES FOR ROLE ani_inference_owner IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO ani_inference_runtime;
