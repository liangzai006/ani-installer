-- Source: migrations/tenantspace/domain_revision.sql.

-- S4 revision-1 close terminal reason for each original acceptance database.
--
-- The S4 Confirm close tombstone uses REVISION_TERMINATED_BY_CLOSE; the S1
-- preparation terminal reason stays PREPARATION_TERMINATED_BY_CLOSE. Replace
-- the unnamed inline check with the same shape scoped by action.
DO $$
DECLARE
    item record;
BEGIN
    FOR item IN
        SELECT c.conrelid::regclass AS table_name, c.conname
        FROM pg_constraint c
        WHERE c.contype = 'c'
          AND c.conrelid = 'tenantspace.domain_commands'::regclass
          AND pg_get_constraintdef(c.oid) LIKE '%PREPARATION_TERMINATED_BY_CLOSE%'
    LOOP
        EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I', item.table_name, item.conname);
    END LOOP;
END $$;

ALTER TABLE tenantspace.domain_commands ADD CONSTRAINT domain_commands_terminated_reason_check CHECK (
    phase <> 'TERMINATED'
    OR (
        closed_by_operation_id IS NOT NULL AND terminated_at IS NOT NULL
        AND result_ref IS NOT NULL AND effect IS NULL AND retryable = false
        AND (
            (action = 'CONFIRM_REVISION' AND reason_code = 'REVISION_TERMINATED_BY_CLOSE')
            OR (action <> 'CONFIRM_REVISION' AND reason_code = 'PREPARATION_TERMINATED_BY_CLOSE')
        )
    )
);
