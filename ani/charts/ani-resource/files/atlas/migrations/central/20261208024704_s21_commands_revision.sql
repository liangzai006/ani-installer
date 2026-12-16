-- Source: migrations/tenantspace/commands_revision.sql.

-- S4 revision-1 close terminal reason for the central command library.
--
-- The original S1 constraint only allowed PREPARATION_TERMINATED_BY_CLOSE.
-- The S4 Confirm close tombstone uses REVISION_TERMINATED_BY_CLOSE while S1
-- preparation keeps its original reason. Replace the unnamed inline check with
-- the same shape scoped by action; no terminal row may mix the two reasons.
DO $$
DECLARE
    item record;
BEGIN
    FOR item IN
        SELECT c.conrelid::regclass AS table_name, c.conname
        FROM pg_constraint c
        WHERE c.contype = 'c'
          AND c.conrelid IN ('tenantspace.commands'::regclass, 'tenantspace.command_targets'::regclass)
          AND pg_get_constraintdef(c.oid) LIKE '%PREPARATION_TERMINATED_BY_CLOSE%'
    LOOP
        EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I', item.table_name, item.conname);
    END LOOP;
END $$;

ALTER TABLE tenantspace.commands ADD CONSTRAINT commands_terminated_reason_check CHECK (
    phase <> 'TERMINATED'
    OR (
        closed_by_operation_id IS NOT NULL AND terminated_at IS NOT NULL
        AND result_ref IS NOT NULL AND effect IS NULL AND retryable = false
        AND cancelled_at IS NULL AND cancelled_command_bytes IS NULL
        AND (
            (action = 'CONFIRM_REVISION' AND reason_code = 'REVISION_TERMINATED_BY_CLOSE')
            OR (action <> 'CONFIRM_REVISION' AND reason_code = 'PREPARATION_TERMINATED_BY_CLOSE')
        )
    )
);

ALTER TABLE tenantspace.command_targets ADD CONSTRAINT command_targets_terminated_reason_check CHECK (
    phase <> 'TERMINATED'
    OR (
        closed_by_operation_id IS NOT NULL AND terminated_at IS NOT NULL
        AND result_ref IS NOT NULL AND effect IS NULL
        AND (
            (action = 'CONFIRM_REVISION' AND reason_code = 'REVISION_TERMINATED_BY_CLOSE')
            OR (action <> 'CONFIRM_REVISION' AND reason_code = 'PREPARATION_TERMINATED_BY_CLOSE')
        )
    )
);
