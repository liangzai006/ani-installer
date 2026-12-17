-- Source: migrations/sandbox/022_tenantspace_retirement.sql.

-- S3 base-space retirement facts. The original primary key, operation
-- uniqueness, phase, namespace UID and pending constraints stay unchanged.
-- Historical rows default to NONE/UNKNOWN and are never bulk-assigned an
-- authority from namespace_origin alone.
ALTER TABLE sandbox.tenant_spaces
    ADD COLUMN retirement_state text NOT NULL DEFAULT 'NONE',
    ADD COLUMN retirement_authority text NOT NULL DEFAULT 'UNKNOWN',
    ADD COLUMN namespace_owner_ref text NULL,
    ADD COLUMN retirement_command_id uuid NULL,
    ADD COLUMN retirement_effect text NULL,
    ADD COLUMN handoff_ref text NULL,
    ADD COLUMN retired_at timestamptz NULL;

ALTER TABLE sandbox.tenant_spaces
    ADD CONSTRAINT tenant_spaces_retirement_state_check
        CHECK (retirement_state IN ('NONE', 'WAIT_DEPENDENCIES', 'REVOKING', 'DELETING', 'WAIT_HANDOFF', 'RETIRED', 'REVIEW')),
    ADD CONSTRAINT tenant_spaces_retirement_authority_check
        CHECK (retirement_authority IN ('PLATFORM_OWNED', 'EXTERNAL', 'UNKNOWN')),
    ADD CONSTRAINT tenant_spaces_retirement_effect_check
        CHECK (retirement_effect IS NULL OR retirement_effect IN ('DELETED', 'HANDED_OFF', 'NOT_CREATED')),
    ADD CONSTRAINT tenant_spaces_retirement_authority_ref_check
        CHECK (retirement_authority = 'UNKNOWN' OR
               (namespace_owner_ref IS NOT NULL AND namespace_uid IS NOT NULL));
