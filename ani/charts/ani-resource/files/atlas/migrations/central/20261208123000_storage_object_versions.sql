-- Res object-version retirement: per-bucket scan state on the original close
-- item and the narrow version/marker child inventory.
--
-- The columns are nullable/defaulted so domains that never run the object
-- version scan keep the shared layout untouched. STORAGE owns every non-default
-- value. The scan generation is monotonic per bucket; a completed generation
-- can never exceed the current generation.
ALTER TABLE tenantspace.close_items
    ADD COLUMN IF NOT EXISTS object_scan_phase text,
    ADD COLUMN IF NOT EXISTS object_scan_generation bigint NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS object_scan_complete_generation bigint NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS object_scan_cursor jsonb DEFAULT '{"scope_index":0,"scope_complete":false}'::jsonb,
    ADD COLUMN IF NOT EXISTS object_verified_at timestamptz,
    ADD COLUMN IF NOT EXISTS object_backend_ref text;

ALTER TABLE tenantspace.close_items
    ADD CONSTRAINT close_items_object_scan_phase_check
    CHECK (object_scan_phase IS NULL OR object_scan_phase IN
        ('INVENTORY','DELETE_DATA','VERIFY_DATA','DELETE_MARKERS','FINAL_SCAN','COMPLETE'));

ALTER TABLE tenantspace.close_items
    ADD CONSTRAINT close_items_object_scan_generation_check
    CHECK (object_scan_generation >= 0
        AND object_scan_complete_generation >= 0
        AND object_scan_complete_generation <= object_scan_generation);

CREATE TABLE IF NOT EXISTS tenantspace.storage_object_versions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    command_id uuid NOT NULL REFERENCES tenantspace.domain_commands(subcommand_id) ON DELETE RESTRICT,
    tenant_id uuid NOT NULL,
    bucket_id text NOT NULL,
    backend_ref text NOT NULL,
    physical_bucket text NOT NULL,
    object_key text NOT NULL,
    version_kind text NOT NULL,
    object_version_id text NOT NULL,
    phase text NOT NULL,
    first_seen_generation bigint NOT NULL,
    last_seen_generation bigint NOT NULL,
    last_error text,
    deleted_observed_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    CONSTRAINT storage_object_versions_kind_check
        CHECK (version_kind IN ('UNVERSIONED','VERSION','DELETE_MARKER')),
    CONSTRAINT storage_object_versions_version_id_check
        CHECK ((version_kind = 'UNVERSIONED' AND object_version_id = '')
            OR (version_kind IN ('VERSION','DELETE_MARKER') AND object_version_id <> '')),
    CONSTRAINT storage_object_versions_phase_check
        CHECK (phase IN ('PENDING','DELETE_ACKED','DELETED','BLOCKED')),
    CONSTRAINT storage_object_versions_generation_check
        CHECK (first_seen_generation > 0 AND last_seen_generation >= first_seen_generation),
    CONSTRAINT storage_object_versions_deleted_check
        CHECK (phase <> 'DELETED' OR deleted_observed_at IS NOT NULL),
    CONSTRAINT storage_object_versions_identity_key
        UNIQUE (command_id, backend_ref, physical_bucket, object_key, object_version_id),
    CONSTRAINT storage_object_versions_bucket_fk
        FOREIGN KEY (tenant_id, bucket_id)
        REFERENCES tenantspace.storage_managed_buckets (tenant_id, bucket_id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS storage_object_versions_pending_idx
    ON tenantspace.storage_object_versions (command_id, bucket_id, phase, id);

-- Runtime access: the storage version journal is written by the Res runtime
-- and the Sandbox runtime uses the same central close-items layout.
GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE tenantspace.storage_object_versions
TO "{{ .runtime_role_identifier }}", "{{ .sandbox_runtime_role_identifier }}";
