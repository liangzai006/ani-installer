DO $runtime_roles$
DECLARE
    runtime_role text := E'{{ .runtime_role_literal }}';
    vm_runtime_role text := E'{{ .vm_runtime_role_literal }}';
BEGIN
    IF current_user IN (runtime_role, vm_runtime_role) THEN
        RAISE EXCEPTION 'Res migration owner and runtime roles must differ';
    END IF;
    PERFORM delete_expected_version FROM tenantspace.close_items LIMIT 0;
    IF to_regclass('instance.compute_presets') IS NOT NULL
       OR NOT EXISTS (SELECT 1 FROM pg_constraint
         WHERE conrelid = 'compute.presets'::regclass AND conname = 'presets_check' AND convalidated)
    THEN
        RAISE EXCEPTION 'compute preset cutover must be complete before runtime grants';
    END IF;
END;
$runtime_roles$;

GRANT USAGE ON SCHEMA instance TO "{{ .runtime_role_identifier }}";
GRANT SELECT, INSERT, UPDATE ON TABLE instance.instances,
    instance.instance_operations,
    instance.instance_work,
    instance.workspace_bindings,
    instance.instance_quota_release_outbox,
    instance.borrowed_volume_references,
    instance.borrowed_pvc_guards,
    instance.network_submissions
TO "{{ .runtime_role_identifier }}";
GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE instance.client_request_receipts
TO "{{ .runtime_role_identifier }}";
REVOKE ALL ON SCHEMA compute FROM PUBLIC;
REVOKE CREATE ON SCHEMA compute FROM "{{ .runtime_role_identifier }}";
GRANT USAGE ON SCHEMA compute TO "{{ .runtime_role_identifier }}";
GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE compute.presets
TO "{{ .runtime_role_identifier }}";
GRANT USAGE ON SCHEMA tenantspace TO "{{ .runtime_role_identifier }}";
GRANT SELECT, INSERT, UPDATE ON TABLE tenantspace.domain_fences,
    tenantspace.domain_commands,
    tenantspace.close_items,
    tenantspace.instance_access_objects
TO "{{ .runtime_role_identifier }}";
REVOKE ALL ON TABLE tenantspace.maintenance_gates FROM "{{ .runtime_role_identifier }}";
GRANT SELECT ON TABLE tenantspace.maintenance_gates
TO "{{ .runtime_role_identifier }}";

GRANT USAGE ON SCHEMA vm TO "{{ .vm_runtime_role_identifier }}";
GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE vm.virtual_machines,
    vm.disks,
    vm.operations,
    vm.snapshots,
    vm.guest_initializations,
    vm.client_request_receipts,
    vm.observation_work,
    vm.images,
    vm.image_requests,
    vm.image_source_references
TO "{{ .vm_runtime_role_identifier }}";
GRANT SELECT, INSERT, UPDATE ON TABLE vm.image_upload_issuances,
    vm.clone_source_references
TO "{{ .vm_runtime_role_identifier }}";
GRANT USAGE ON SCHEMA tenantspace TO "{{ .vm_runtime_role_identifier }}";
GRANT SELECT, INSERT, UPDATE ON TABLE tenantspace.domain_fences,
    tenantspace.domain_commands,
    tenantspace.close_items,
    tenantspace.vm_image_access_bindings
TO "{{ .vm_runtime_role_identifier }}";
REVOKE ALL ON TABLE tenantspace.maintenance_gates FROM "{{ .vm_runtime_role_identifier }}";
GRANT SELECT ON TABLE tenantspace.maintenance_gates
TO "{{ .vm_runtime_role_identifier }}";
DO $retire_ledger$
BEGIN
    IF to_regclass('instance.schema_version') IS NOT NULL THEN
        REVOKE ALL ON TABLE instance.schema_version FROM PUBLIC;
        EXECUTE format('REVOKE ALL ON TABLE instance.schema_version FROM %I', E'{{ .runtime_role_literal }}');
    END IF;
    IF to_regclass('compute.schema_version') IS NOT NULL THEN
        REVOKE ALL ON TABLE compute.schema_version FROM PUBLIC;
        EXECUTE format('REVOKE ALL ON TABLE compute.schema_version FROM %I', E'{{ .runtime_role_literal }}');
    END IF;
    IF to_regclass('vm.schema_version') IS NOT NULL THEN
        REVOKE ALL ON TABLE vm.schema_version FROM PUBLIC;
        EXECUTE format('REVOKE ALL ON TABLE vm.schema_version FROM %I', E'{{ .vm_runtime_role_literal }}');
    END IF;
    IF to_regclass('tenantspace.domain_schema_version') IS NOT NULL THEN
        REVOKE ALL ON TABLE tenantspace.domain_schema_version FROM PUBLIC;
        EXECUTE format('REVOKE ALL ON TABLE tenantspace.domain_schema_version FROM %I', E'{{ .runtime_role_literal }}');
        EXECUTE format('REVOKE ALL ON TABLE tenantspace.domain_schema_version FROM %I', E'{{ .vm_runtime_role_literal }}');
    END IF;
END;
$retire_ledger$;
