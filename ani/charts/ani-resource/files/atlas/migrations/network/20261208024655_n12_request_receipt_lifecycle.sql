-- Source: migrations/0045_request_receipt_lifecycle.sql.

ALTER TABLE network_idempotency ADD COLUMN receipt_id uuid NOT NULL DEFAULT gen_random_uuid(),
 ADD COLUMN retention_policy text NOT NULL DEFAULT 'LEGACY_PERMANENT',
 ADD COLUMN terminal_at timestamptz,
 ADD COLUMN expires_at timestamptz;
ALTER TABLE network_idempotency ALTER COLUMN retention_policy DROP DEFAULT,
 ADD UNIQUE(receipt_id),
 ADD CHECK (
  (retention_policy IN ('LEGACY_PERMANENT','INTERNAL_PERMANENT') AND terminal_at IS NULL AND expires_at IS NULL) OR
  (retention_policy='TERMINAL_24H' AND (
   (terminal_at IS NULL AND expires_at IS NULL) OR
   (terminal_at IS NOT NULL AND expires_at IS NOT NULL AND terminal_at>=created_at AND expires_at=terminal_at+interval '24 hours')
  ))
 );
CREATE INDEX network_idempotency_operation ON network_idempotency(tenant_id,operation_id);
CREATE INDEX network_idempotency_expiry ON network_idempotency(expires_at,receipt_id)
 WHERE retention_policy='TERMINAL_24H' AND expires_at IS NOT NULL;

ALTER TABLE network_security_group_idempotency ADD COLUMN receipt_id uuid NOT NULL DEFAULT gen_random_uuid(),
 ADD COLUMN operation_id uuid,
 ADD COLUMN retention_policy text NOT NULL DEFAULT 'LEGACY_PERMANENT',
 ADD COLUMN accepted_at timestamptz,
 ADD COLUMN terminal_at timestamptz,
 ADD COLUMN expires_at timestamptz;
UPDATE network_security_group_idempotency
 SET operation_id=(response->'Operation'->>'ID')::uuid;
ALTER TABLE network_security_group_idempotency ALTER COLUMN operation_id SET NOT NULL,
 ALTER COLUMN retention_policy DROP DEFAULT,
 ADD UNIQUE(receipt_id),
 ADD FOREIGN KEY(tenant_id,operation_id) REFERENCES network_security_group_operations(tenant_id,operation_id),
 ADD CHECK (
  (retention_policy IN ('LEGACY_PERMANENT','INTERNAL_PERMANENT') AND terminal_at IS NULL AND expires_at IS NULL) OR
  (retention_policy='TERMINAL_24H' AND accepted_at IS NOT NULL AND (
   (terminal_at IS NULL AND expires_at IS NULL) OR
   (terminal_at IS NOT NULL AND expires_at IS NOT NULL AND terminal_at>=accepted_at AND expires_at=terminal_at+interval '24 hours')
  ))
 );
CREATE INDEX network_security_group_idempotency_operation ON network_security_group_idempotency(tenant_id,operation_id);
CREATE INDEX network_security_group_idempotency_expiry ON network_security_group_idempotency(expires_at,receipt_id)
 WHERE retention_policy='TERMINAL_24H' AND expires_at IS NOT NULL;
