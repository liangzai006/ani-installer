-- Source: migrations/tenantspace/maintenance_result_repair.sql.

-- A successful fixed target is the existing authority for these two
-- interrupted write boundaries. This transaction has no cross-domain writes.
WITH original_success AS MATERIALIZED (
    SELECT parent.command_id,
           CASE parent.action WHEN 'BEGIN_MAINTENANCE' THEN 'MAINTENANCE_HELD'
                              ELSE 'MAINTENANCE_RELEASED' END AS final_stage,
           target.result_ref, target.observed_at
    FROM tenantspace.commands AS parent
    JOIN tenantspace.command_targets AS target ON target.parent_command_id = parent.command_id
    WHERE parent.action IN ('BEGIN_MAINTENANCE', 'END_MAINTENANCE')
      AND (SELECT count(*) FROM tenantspace.command_targets AS item
           WHERE item.parent_command_id = parent.command_id) = 1
      AND target.action = parent.action
      AND target.domain_scope_key = parent.scope_key
      AND target.request_digest = parent.request_digest
      AND target.request_payload = parent.request_payload
      AND target.domain_code = CASE parent.component_code
            WHEN 'RES_BASE' THEN 'BASE_SANDBOX'
            WHEN 'RES_SANDBOX' THEN 'BASE_SANDBOX'
            WHEN 'RES_IMAGE_PULL' THEN 'IMAGE'
            WHEN 'RES_IMAGE_PUBLISH' THEN 'IMAGE'
            WHEN 'RES_INSTANCE' THEN 'INSTANCE'
            WHEN 'RES_NETWORK' THEN 'NETWORK'
            WHEN 'RES_VM_IMAGE' THEN 'VM'
          END
      AND target.phase = 'SUCCEEDED'
      AND target.effect IS NULL
      AND target.reason_code IS NULL
      AND target.closed_by_operation_id IS NULL
      AND target.terminated_at IS NULL
      AND NULLIF(target.result_ref, '') IS NOT NULL
      AND target.observed_at IS NOT NULL
), unfinished_parent AS (
    UPDATE tenantspace.commands AS parent
    SET phase = 'SUCCEEDED',
        stage = original_success.final_stage,
        effect = NULL,
        reason_code = NULL,
        reason_message = NULL,
        retryable = false,
        result_ref = original_success.result_ref,
        observed_at = original_success.observed_at,
        next_attempt_at = 'infinity',
        updated_at = statement_timestamp()
    FROM original_success
    WHERE parent.command_id = original_success.command_id
      AND (parent.phase IN ('ACCEPTED', 'RUNNING') OR (parent.phase = 'BLOCKED' AND parent.retryable))
)
UPDATE tenantspace.commands AS parent
SET stage = original_success.final_stage,
    updated_at = statement_timestamp()
FROM original_success
WHERE parent.command_id = original_success.command_id
  AND parent.phase = 'SUCCEEDED'
  AND parent.stage = 'ACCEPTED'
  AND parent.effect IS NULL
  AND parent.reason_code IS NULL
  AND parent.reason_message IS NULL
  AND parent.retryable = false
  AND parent.closed_by_operation_id IS NULL
  AND parent.terminated_at IS NULL
  AND parent.result_ref = original_success.result_ref
  AND parent.observed_at IS NOT NULL;
