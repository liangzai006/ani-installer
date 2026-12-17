-- Source: migrations/sandbox/021_tenantspace_base.sql.

-- Neutral base-space facts appended to the original authoritative registration.
-- The original primary key, operation uniqueness, phase, namespace UID and
-- pending constraints are intentionally unchanged. Historical rows stay
-- UNVERIFIED/UNKNOWN with legacy_requires_sandbox=true so they require an
-- explicit read-only verification before any component treats them as ready.
ALTER TABLE sandbox.tenant_spaces
    ADD COLUMN cluster_id text,
    ADD COLUMN namespace_name text,
    ADD COLUMN base_state text NOT NULL DEFAULT 'UNVERIFIED',
    ADD COLUMN namespace_origin text NOT NULL DEFAULT 'UNKNOWN',
    ADD COLUMN legacy_requires_sandbox boolean NOT NULL DEFAULT true,
    ADD COLUMN base_reason text,
    ADD COLUMN base_verified_at timestamptz;

ALTER TABLE sandbox.tenant_spaces
    ADD CONSTRAINT tenant_spaces_base_state_check
        CHECK (base_state IN ('UNVERIFIED', 'OPENING', 'READY', 'BLOCKED', 'REVIEW')),
    ADD CONSTRAINT tenant_spaces_namespace_origin_check
        CHECK (namespace_origin IN ('CREATED', 'REGISTERED', 'UNKNOWN'));
