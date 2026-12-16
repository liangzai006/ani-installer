-- Source: migrations/tenantspace/components_instance.sql.

-- Instance access object receipts. The table lives in the original Instance
-- acceptance database. A namespace-name replacement never adopts the old row.
CREATE TABLE IF NOT EXISTS tenantspace.instance_access_objects (
    resource_tenant_id uuid NOT NULL,
    scope_key text NOT NULL,
    cluster_id text NOT NULL,
    namespace_name text NOT NULL,
    namespace_uid text NOT NULL,
    kind text NOT NULL,
    object_name text NOT NULL,
    object_uid text,
    origin text NOT NULL CHECK (origin IN ('CREATED', 'VERIFIED_EXISTING', 'EXTERNAL_VERIFIED')),
    spec_digest bytea NOT NULL,
    subcommand_id uuid NOT NULL REFERENCES tenantspace.domain_commands(subcommand_id),
    state text NOT NULL CHECK (state IN ('INTENDED', 'APPLIED', 'VERIFIED', 'UNKNOWN', 'REVIEW', 'RETIRED')),
    verified_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    PRIMARY KEY (resource_tenant_id, scope_key, cluster_id, namespace_uid, kind, object_name),
    UNIQUE (resource_tenant_id, scope_key, cluster_id, namespace_name, kind, object_name),
    CHECK (octet_length(spec_digest) = 32)
);
