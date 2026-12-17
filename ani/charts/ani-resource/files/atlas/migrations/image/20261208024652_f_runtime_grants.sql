DO $runtime_roles$
DECLARE
    runtime_role text := E'{{ .runtime_role_literal }}';
BEGIN
    IF current_user IN (runtime_role) THEN
        RAISE EXCEPTION 'Res migration owner and runtime roles must differ';
    END IF;
    PERFORM delete_expected_version, target FROM tenantspace.close_items LIMIT 0;
    PERFORM retired_at FROM tenantspace.image_writer_targets LIMIT 0;
END;
$runtime_roles$;

REVOKE ALL ON SCHEMA image FROM PUBLIC;
REVOKE CREATE ON SCHEMA image FROM "{{ .runtime_role_identifier }}";
GRANT USAGE ON SCHEMA image TO "{{ .runtime_role_identifier }}";
REVOKE ALL ON TABLE image.spaces, image.credentials, image.registrations, image.commands FROM PUBLIC, "{{ .runtime_role_identifier }}";
GRANT SELECT, INSERT, UPDATE ON TABLE image.spaces,
    image.credentials,
    image.registrations,
    image.commands
TO "{{ .runtime_role_identifier }}";
GRANT USAGE ON SCHEMA tenantspace TO "{{ .runtime_role_identifier }}";
GRANT SELECT, INSERT, UPDATE ON TABLE tenantspace.domain_fences,
    tenantspace.domain_commands,
    tenantspace.close_items,
    tenantspace.image_writer_targets
TO "{{ .runtime_role_identifier }}";
REVOKE ALL ON TABLE tenantspace.maintenance_gates FROM "{{ .runtime_role_identifier }}";
GRANT SELECT ON TABLE tenantspace.maintenance_gates
TO "{{ .runtime_role_identifier }}";
DO $retire_ledger$
BEGIN
    IF to_regclass('image.schema_version') IS NOT NULL THEN
        REVOKE ALL ON TABLE image.schema_version FROM PUBLIC;
        EXECUTE format('REVOKE ALL ON TABLE image.schema_version FROM %I', E'{{ .runtime_role_literal }}');
    END IF;
    IF to_regclass('tenantspace.domain_schema_version') IS NOT NULL THEN
        REVOKE ALL ON TABLE tenantspace.domain_schema_version FROM PUBLIC;
        EXECUTE format('REVOKE ALL ON TABLE tenantspace.domain_schema_version FROM %I', E'{{ .runtime_role_literal }}');
    END IF;
END;
$retire_ledger$;
