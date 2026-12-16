DO $runtime_roles$
DECLARE
    runtime_role text := E'{{ .runtime_role_literal }}';
    sandbox_runtime_role text := E'{{ .sandbox_runtime_role_literal }}';
BEGIN
    IF current_user IN (runtime_role, sandbox_runtime_role) THEN
        RAISE EXCEPTION 'Res migration owner and runtime roles must differ';
    END IF;
    PERFORM delete_expected_version FROM tenantspace.close_items LIMIT 0;
    PERFORM 1 FROM tenantspace.storage_write_intents LIMIT 0;
    PERFORM 1 FROM tenantspace.storage_managed_buckets LIMIT 0;
END;
$runtime_roles$;

GRANT USAGE ON SCHEMA sandbox TO "{{ .runtime_role_identifier }}";
GRANT SELECT, INSERT, UPDATE ON TABLE sandbox.sandboxes,
    sandbox.operations,
    sandbox.work,
    sandbox.workspace_bindings,
    sandbox.code_runs,
    sandbox.file_operations,
    sandbox.access_tokens,
    sandbox.tenant_spaces,
    sandbox.tenant_space_mutations,
    sandbox.pod_history,
    sandbox.preview_ports,
    sandbox.preview_port_operations,
    sandbox.checkpoints,
    sandbox.checkpoint_transfers,
    sandbox.workspace_generations,
    sandbox.checkpoint_transfer_rejections,
    sandbox.checkpoint_clone_identity_conflicts
TO "{{ .runtime_role_identifier }}";
GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE sandbox.client_request_receipts
TO "{{ .runtime_role_identifier }}";
GRANT USAGE ON SCHEMA tenantspace TO "{{ .runtime_role_identifier }}";
GRANT SELECT, INSERT, UPDATE ON TABLE tenantspace.domain_fences,
    tenantspace.domain_commands,
    tenantspace.close_items,
    tenantspace.commands,
    tenantspace.command_targets,
    tenantspace.storage_write_intents,
    tenantspace.storage_managed_buckets
TO "{{ .runtime_role_identifier }}";
REVOKE ALL ON TABLE tenantspace.maintenance_gates FROM "{{ .runtime_role_identifier }}";
GRANT SELECT ON TABLE tenantspace.maintenance_gates
TO "{{ .runtime_role_identifier }}";

GRANT USAGE ON SCHEMA sandbox TO "{{ .sandbox_runtime_role_identifier }}";
GRANT SELECT, INSERT, UPDATE ON TABLE sandbox.sandboxes,
    sandbox.operations,
    sandbox.work,
    sandbox.workspace_bindings,
    sandbox.code_runs,
    sandbox.file_operations,
    sandbox.access_tokens,
    sandbox.tenant_spaces,
    sandbox.tenant_space_mutations,
    sandbox.pod_history,
    sandbox.preview_ports,
    sandbox.preview_port_operations,
    sandbox.checkpoints,
    sandbox.checkpoint_transfers,
    sandbox.workspace_generations,
    sandbox.checkpoint_transfer_rejections,
    sandbox.checkpoint_clone_identity_conflicts
TO "{{ .sandbox_runtime_role_identifier }}";
GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE sandbox.client_request_receipts
TO "{{ .sandbox_runtime_role_identifier }}";
GRANT USAGE ON SCHEMA tenantspace TO "{{ .sandbox_runtime_role_identifier }}";
GRANT SELECT, INSERT, UPDATE ON TABLE tenantspace.domain_fences,
    tenantspace.domain_commands,
    tenantspace.close_items
TO "{{ .sandbox_runtime_role_identifier }}";
REVOKE ALL ON TABLE tenantspace.maintenance_gates FROM "{{ .sandbox_runtime_role_identifier }}";
GRANT SELECT ON TABLE tenantspace.maintenance_gates
TO "{{ .sandbox_runtime_role_identifier }}";

DO $retire_ledger$
BEGIN
    IF to_regclass('sandbox.schema_version') IS NOT NULL THEN
        REVOKE ALL ON TABLE sandbox.schema_version FROM PUBLIC;
        EXECUTE format('REVOKE ALL ON TABLE sandbox.schema_version FROM %I', E'{{ .runtime_role_literal }}');
        EXECUTE format('REVOKE ALL ON TABLE sandbox.schema_version FROM %I', E'{{ .sandbox_runtime_role_literal }}');
    END IF;
    IF to_regclass('tenantspace.schema_version') IS NOT NULL THEN
        REVOKE ALL ON TABLE tenantspace.schema_version FROM PUBLIC;
        EXECUTE format('REVOKE ALL ON TABLE tenantspace.schema_version FROM %I', E'{{ .runtime_role_literal }}');
        EXECUTE format('REVOKE ALL ON TABLE tenantspace.schema_version FROM %I', E'{{ .sandbox_runtime_role_literal }}');
    END IF;
    IF to_regclass('tenantspace.domain_schema_version') IS NOT NULL THEN
        REVOKE ALL ON TABLE tenantspace.domain_schema_version FROM PUBLIC;
        EXECUTE format('REVOKE ALL ON TABLE tenantspace.domain_schema_version FROM %I', E'{{ .runtime_role_literal }}');
        EXECUTE format('REVOKE ALL ON TABLE tenantspace.domain_schema_version FROM %I', E'{{ .sandbox_runtime_role_literal }}');
    END IF;
END;
$retire_ledger$;
