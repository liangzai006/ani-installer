-- Source: migrations/0038_intranet_pool_tenant_access.sql.

-- Online tenant admission and VPC candidates are owned by PostgreSQL.
ALTER TABLE network_platform_subnets ADD COLUMN source_pool_id text,
 ADD FOREIGN KEY(cluster_id,source_pool_id) REFERENCES network_public_pools(cluster_id,resource_id);
CREATE UNIQUE INDEX network_platform_subnets_source_pool ON network_platform_subnets(cluster_id,source_pool_id) WHERE source_pool_id IS NOT NULL;
ALTER TABLE network_platform_vpcs DROP CONSTRAINT network_platform_vpcs_provider_name_check,
 ADD CHECK(provider_name<>'');
CREATE TABLE network_vpc_cidr_presets (
 cluster_id text NOT NULL, cidr cidr NOT NULL, display_order bigint NOT NULL,
 PRIMARY KEY(cluster_id,cidr)
);
ALTER TABLE network_platform_operations DROP CONSTRAINT network_platform_operations_kind_check;
ALTER TABLE network_platform_operations ADD CHECK(kind IN (
 'adopt_device','create_vlan','delete_vlan','create_egress_gateway','delete_egress_gateway',
 'create_public_pool','delete_public_pool','set_pool_allocation','set_default_pool','verify_public_pool',
 'create_intranet_pool','delete_intranet_pool','verify_intranet_pool','set_intranet_pool_allocation',
 'set_default_intranet_pool','set_intranet_pool_auto_allocation','set_intranet_pool_tenant_access'));
