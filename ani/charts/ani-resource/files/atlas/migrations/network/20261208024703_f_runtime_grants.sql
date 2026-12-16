DO $runtime_roles$
DECLARE
    runtime_role text := E'{{ .runtime_role_literal }}';
BEGIN
    IF current_user IN (runtime_role) THEN
        RAISE EXCEPTION 'Res migration owner and runtime roles must differ';
    END IF;
    PERFORM delete_expected_version FROM tenantspace.close_items LIMIT 0;
    EXECUTE format('REVOKE CREATE, TEMPORARY ON DATABASE %I FROM PUBLIC', current_database());
END;
$runtime_roles$;

REVOKE CREATE ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO "{{ .runtime_role_identifier }}";
REVOKE ALL ON TABLE public.network_cluster_identity_receipts,
    public.network_vpc_cidr_presets,
    public.network_platform_vpcs,
    public.network_platform_subnets,
    public.network_platform_network_observations,
    public.network_vnics,
    public.network_vnic_bindings,
    public.network_vnic_eip_bindings,
    public.network_security_groups,
    public.network_security_group_targets,
    public.network_security_group_references,
    public.network_security_group_operations,
    public.network_security_group_idempotency,
    public.network_security_group_reconciliations,
    public.network_vm_namespaces,
    public.network_default_vpc_egresses,
    public.network_default_vpc_egress_operations,
    public.network_default_vpc_egress_idempotency,
    public.network_default_vpc_egress_history,
    public.network_legacy_device_retirements,
    public.network_legacy_device_retirement_idempotency,
    public.network_legacy_device_retirement_history,
    public.network_virtual_switches,
    public.network_virtual_switch_operations,
    public.network_virtual_switch_idempotency,
    public.network_virtual_switch_reconciliations,
    public.network_virtual_switch_history,
    public.network_lb_retired_bindings,
    public.network_lb_configuration_listeners,
    public.network_lb_listener_members,
    public.network_lb_listeners,
    public.network_lb_configurations,
    public.network_lb_members,
    public.network_lb_configuration_members,
    public.network_lb_subnet_refs,
    public.network_lb_components,
    public.network_lb_capabilities,
    public.network_default_intranet_pools,
    public.network_load_balancers,
    public.network_eip_claims,
    public.network_lb_vip_intents,
    public.network_vpc_base_connectivity,
    public.network_connectivity_rollout,
    public.network_base_backfill_runs,
    public.network_base_backfill_candidates,
    public.network_tenant_namespaces,
    public.network_platform_resources,
    public.network_device_adoptions,
    public.network_vlan_networks,
    public.network_egress_gateways,
    public.network_public_pools,
    public.network_default_public_pools,
    public.network_platform_operations,
    public.network_platform_idempotency,
    public.network_platform_reconciliations,
    public.network_platform_history,
    public.network_eips,
    public.network_snat_bindings,
    public.network_attachment_consumer_snapshots,
    public.network_subnets,
    public.network_attachments,
    public.network_attachment_history,
    public.network_vpcs,
    public.network_operations,
    public.network_reconciliations,
    public.network_idempotency,
    public.network_provider_bindings,
    public.network_resource_history
FROM PUBLIC, "{{ .runtime_role_identifier }}";

GRANT SELECT ON TABLE public.network_cluster_identity_receipts
TO "{{ .runtime_role_identifier }}";

GRANT SELECT, INSERT, DELETE ON TABLE public.network_vpc_cidr_presets,
    public.network_idempotency
TO "{{ .runtime_role_identifier }}";

GRANT SELECT, INSERT, UPDATE ON TABLE public.network_platform_vpcs,
    public.network_platform_subnets,
    public.network_platform_network_observations,
    public.network_vnics,
    public.network_vnic_bindings,
    public.network_vnic_eip_bindings,
    public.network_security_groups,
    public.network_security_group_targets,
    public.network_security_group_references,
    public.network_security_group_operations,
    public.network_security_group_reconciliations,
    public.network_vm_namespaces,
    public.network_default_vpc_egresses,
    public.network_default_vpc_egress_operations,
    public.network_legacy_device_retirements,
    public.network_virtual_switches,
    public.network_virtual_switch_operations,
    public.network_virtual_switch_reconciliations,
    public.network_lb_configuration_listeners,
    public.network_lb_listener_members,
    public.network_lb_listeners,
    public.network_lb_configurations,
    public.network_lb_members,
    public.network_lb_configuration_members,
    public.network_lb_subnet_refs,
    public.network_lb_components,
    public.network_lb_capabilities,
    public.network_default_intranet_pools,
    public.network_load_balancers,
    public.network_eip_claims,
    public.network_lb_vip_intents,
    public.network_vpc_base_connectivity,
    public.network_connectivity_rollout,
    public.network_base_backfill_runs,
    public.network_base_backfill_candidates,
    public.network_tenant_namespaces,
    public.network_platform_resources,
    public.network_device_adoptions,
    public.network_vlan_networks,
    public.network_egress_gateways,
    public.network_public_pools,
    public.network_default_public_pools,
    public.network_platform_operations,
    public.network_platform_reconciliations,
    public.network_eips,
    public.network_snat_bindings,
    public.network_attachment_consumer_snapshots,
    public.network_subnets,
    public.network_attachments,
    public.network_attachment_history,
    public.network_vpcs,
    public.network_operations,
    public.network_reconciliations,
    public.network_provider_bindings
TO "{{ .runtime_role_identifier }}";

GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE public.network_security_group_idempotency
TO "{{ .runtime_role_identifier }}";

GRANT SELECT, INSERT ON TABLE public.network_default_vpc_egress_idempotency,
    public.network_default_vpc_egress_history,
    public.network_legacy_device_retirement_idempotency,
    public.network_legacy_device_retirement_history,
    public.network_virtual_switch_idempotency,
    public.network_virtual_switch_history,
    public.network_lb_retired_bindings,
    public.network_platform_idempotency,
    public.network_platform_history,
    public.network_resource_history
TO "{{ .runtime_role_identifier }}";

GRANT UPDATE (terminal_at, expires_at) ON TABLE public.network_idempotency
TO "{{ .runtime_role_identifier }}";
GRANT USAGE ON SCHEMA tenantspace TO "{{ .runtime_role_identifier }}";
GRANT SELECT, INSERT, UPDATE ON TABLE tenantspace.domain_fences,
    tenantspace.domain_commands,
    tenantspace.close_items,
    tenantspace.network_access_objects
TO "{{ .runtime_role_identifier }}";
REVOKE ALL ON TABLE tenantspace.maintenance_gates FROM "{{ .runtime_role_identifier }}";
GRANT SELECT ON TABLE tenantspace.maintenance_gates
TO "{{ .runtime_role_identifier }}";
DO $retire_ledger$
BEGIN
    IF to_regclass('public.network_schema_version') IS NOT NULL THEN
        REVOKE ALL ON TABLE public.network_schema_version FROM PUBLIC;
        EXECUTE format('REVOKE ALL ON TABLE public.network_schema_version FROM %I', E'{{ .runtime_role_literal }}');
    END IF;
    IF to_regclass('tenantspace.domain_schema_version') IS NOT NULL THEN
        REVOKE ALL ON TABLE tenantspace.domain_schema_version FROM PUBLIC;
        EXECUTE format('REVOKE ALL ON TABLE tenantspace.domain_schema_version FROM %I', E'{{ .runtime_role_literal }}');
    END IF;
END;
$retire_ledger$;
