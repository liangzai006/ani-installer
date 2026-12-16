-- Source: migrations/vm/013_image_upload_issuances.sql.

-- 013: durable upload issuance intent for the tenant-space permanent close.
--
-- One row records the signed intent and eventual result of one CDI upload
-- session. The bearer token, upload URL and any invented expiry are never
-- stored: issued_at/expires_at stay NULL until CDI actually returns them.
-- The original vm.images.native session identity remains authoritative; this
-- table is the cross-close audit of the issuance window.
CREATE TABLE IF NOT EXISTS vm.image_upload_issuances (
    issuance_id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL,
    image_id uuid NOT NULL,
    session_id text NOT NULL,
    state text NOT NULL CHECK (state IN ('ACCEPTED', 'ISSUED', 'FAILED', 'UNKNOWN', 'CLOSED')),
    target_namespace_uid text,
    source_pvc_uid text,
    issued_at timestamptz,
    expires_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    UNIQUE (tenant_id, image_id, session_id)
);

CREATE INDEX IF NOT EXISTS vm_image_upload_issuance_state
    ON vm.image_upload_issuances (tenant_id, state);
