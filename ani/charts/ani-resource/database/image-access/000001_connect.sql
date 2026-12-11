REVOKE ALL ON DATABASE ani_resource_image FROM PUBLIC;
GRANT CONNECT ON DATABASE ani_resource_image TO ani_resource_image_owner, ani_resource_image_runtime;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
