REVOKE ALL ON DATABASE ani_resource_compute FROM PUBLIC;
GRANT CONNECT ON DATABASE ani_resource_compute TO ani_resource_owner, ani_resource_runtime, ani_resource_image_runtime;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
