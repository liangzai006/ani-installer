-- Source: migrations/tenantspace/maintenance_archive.sql.

-- Archive only the original supported empty hold with its local Begin receipt.
UPDATE tenantspace.maintenance_gates AS gate
SET state = 'RELEASED',
    released_at = statement_timestamp(),
    updated_at = statement_timestamp(),
    reason_code = 'RES_COMPONENT_MAINTENANCE_RETIRED'
FROM tenantspace.domain_commands AS receipt
WHERE gate.state = 'HELD'
  AND cardinality(gate.affected_actions) = 0
  AND receipt.parent_command_id = gate.maintenance_command_id
  AND receipt.domain_code = gate.domain_code
  AND receipt.resource_tenant_id = gate.tenant_id
  AND receipt.component_code = gate.component_code
  AND receipt.scope_key = gate.scope_key
  AND receipt.action = 'BEGIN_MAINTENANCE'
  AND receipt.phase = 'SUCCEEDED'
  AND receipt.stage = 'MAINTENANCE_HELD'
  AND receipt.effect IS NULL
  AND receipt.closed_by_operation_id IS NULL
  AND receipt.request_payload #>> '{command,target_revision}' = '1'
  AND COALESCE(receipt.request_payload->'affected_actions', '[]'::jsonb) = '[]'::jsonb;
