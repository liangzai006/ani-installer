-- Source: migrations/tenantspace/components_image.sql.

-- Image component preparation record. The table lives in the original Image
-- acceptance database, next to the original project/credential tables.
CREATE TABLE IF NOT EXISTS tenantspace.image_writer_targets (
    resource_tenant_id uuid NOT NULL,
    scope_key text NOT NULL,
    cluster_id text NOT NULL,
    namespace_name text NOT NULL,
    namespace_uid text NOT NULL,
    role_uid text,
    binding_uid text,
    res_sa_namespace text NOT NULL,
    res_sa_name text NOT NULL,
    spec_digest bytea NOT NULL,
    applied_revision bigint,
    verified_at timestamptz,
    PRIMARY KEY (resource_tenant_id, scope_key, cluster_id, namespace_uid),
    UNIQUE (resource_tenant_id, scope_key, cluster_id, namespace_name),
    CHECK (octet_length(spec_digest) = 32),
    CHECK (applied_revision IS NULL OR applied_revision > 0)
);
