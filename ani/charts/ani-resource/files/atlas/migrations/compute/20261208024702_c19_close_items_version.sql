-- Source: migrations/tenantspace/close_items_version.sql.

-- S3-RES-COMPUTE: freeze the observed original Instance version before the
-- first owner-issued DELETE. The version is captured inside the INSTANCE domain
-- gate; retries must reuse this value and never substitute 0 to skip the check.
ALTER TABLE tenantspace.close_items
    ADD COLUMN IF NOT EXISTS delete_expected_version bigint
    CHECK (delete_expected_version IS NULL OR delete_expected_version > 0);
