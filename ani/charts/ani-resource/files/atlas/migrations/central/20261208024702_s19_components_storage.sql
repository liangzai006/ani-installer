-- Source: migrations/tenantspace/components_storage.sql.

-- Storage tenant-close write journal and managed bucket registry.
--
-- Storage has no original relational database; S1 fixes this domain to the
-- central tenant-space database. The journal is not a historical PVC asset
-- directory: PVCs are still enumerated through the original Kubernetes list by
-- managed labels. The registry is only the set of physical dynamic buckets this
-- service has positively identified as platform-managed.
CREATE TABLE IF NOT EXISTS tenantspace.storage_write_intents (
    intent_id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL,
    scope_key text NOT NULL,
    kind text NOT NULL,
    resource_key text NOT NULL,
    request_digest bytea NOT NULL,
    state text NOT NULL,
    cluster_id text,
    namespace_name text,
    namespace_uid text,
    object_uid text,
    physical_bucket text,
    key text,
    expires_at timestamptz,
    result jsonb,
    lease_generation bigint NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    CHECK (octet_length(request_digest) = 32),
    CHECK (kind IN ('CREATE_VOLUME', 'UPDATE_VOLUME', 'CREATE_BUCKET', 'UPLOAD_URL')),
    CHECK (state IN ('ACCEPTED', 'RUNNING', 'SUCCEEDED', 'FAILED', 'UNKNOWN'))
);

CREATE INDEX IF NOT EXISTS storage_write_intents_tenant_state_idx
    ON tenantspace.storage_write_intents (tenant_id, state);

CREATE INDEX IF NOT EXISTS storage_write_intents_bucket_expiry_idx
    ON tenantspace.storage_write_intents (tenant_id, physical_bucket, expires_at);

CREATE TABLE IF NOT EXISTS tenantspace.storage_managed_buckets (
    tenant_id uuid NOT NULL,
    bucket_id text NOT NULL,
    physical_name text UNIQUE NOT NULL,
    origin text NOT NULL,
    ownership_verified boolean NOT NULL DEFAULT false,
    created_intent_id uuid,
    state text NOT NULL,
    verified_at timestamptz,
    retired_at timestamptz,
    PRIMARY KEY (tenant_id, bucket_id),
    CHECK (origin IN ('CREATED', 'VERIFIED_LEGACY', 'EXTERNAL')),
    CHECK (state IN ('ACTIVE', 'CLOSING', 'RETIRED'))
);
