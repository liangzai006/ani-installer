REVOKE ALL ON DATABASE ani_resource_network FROM PUBLIC;
GRANT CONNECT ON DATABASE ani_resource_network TO ani_resource_net_owner, ani_resource_net_runtime;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
