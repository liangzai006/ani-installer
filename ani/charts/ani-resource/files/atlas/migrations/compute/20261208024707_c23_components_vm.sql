-- Source: migrations/tenantspace/components_vm.sql.

-- VM image upload tenant binding receipt. The platform ClusterRole stays
-- deployment-owned; this table only records the per-tenant RoleBinding.
CREATE TABLE IF NOT EXISTS tenantspace.vm_image_access_bindings (
    resource_tenant_id uuid NOT NULL,
    scope_key text NOT NULL,
    cluster_id text NOT NULL,
    namespace_name text NOT NULL,
    namespace_uid text NOT NULL,
    binding_name text NOT NULL,
    binding_uid text,
    role_ref text NOT NULL,
    subject_kind text NOT NULL,
    subject_name text NOT NULL,
    subject_namespace text,
    origin text NOT NULL CHECK (origin IN ('CREATED', 'VERIFIED_EXISTING', 'EXTERNAL_VERIFIED')),
    spec_digest bytea NOT NULL,
    subcommand_id uuid NOT NULL REFERENCES tenantspace.domain_commands(subcommand_id),
    state text NOT NULL CHECK (state IN ('INTENDED', 'APPLIED', 'VERIFIED', 'UNKNOWN', 'REVIEW', 'RETIRED')),
    verified_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    PRIMARY KEY (resource_tenant_id, scope_key, cluster_id, namespace_uid),
    UNIQUE (resource_tenant_id, scope_key, cluster_id, namespace_name),
    CHECK (octet_length(spec_digest) = 32)
);
