-- Source: migrations/instance/012_client_request_receipts.sql.

ALTER TABLE instance.instance_operations ADD COLUMN terminal_at timestamptz;

CREATE TABLE instance.client_request_receipts (
 receipt_id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 tenant_id uuid NOT NULL,
 instance_id uuid NOT NULL,
 action text NOT NULL,
 client_key text NOT NULL,
 request_digest text NOT NULL,
 operation_id uuid NOT NULL,
 retention_policy text NOT NULL,
 accepted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 terminal_at timestamptz,
 expires_at timestamptz,
 UNIQUE(tenant_id,instance_id,action,client_key),
 FOREIGN KEY(tenant_id,operation_id) REFERENCES instance.instance_operations(tenant_id,operation_id),
 CHECK (
  (retention_policy='LEGACY_PERMANENT' AND terminal_at IS NULL AND expires_at IS NULL) OR
  (retention_policy='TERMINAL_24H' AND (
   (terminal_at IS NULL AND expires_at IS NULL) OR
   (terminal_at IS NOT NULL AND expires_at IS NOT NULL AND terminal_at>=accepted_at AND expires_at=terminal_at+interval '24 hours')
  ))
 )
);

INSERT INTO instance.client_request_receipts
 (tenant_id,instance_id,action,client_key,request_digest,operation_id,retention_policy,accepted_at)
SELECT tenant_id,instance_id,action,idempotency_key,request_hash,operation_id,'LEGACY_PERMANENT',created_at
FROM instance.instance_operations
WHERE action NOT IN ('create','delete');

DO $$
DECLARE key_constraint text;
BEGIN
 SELECT c.conname INTO STRICT key_constraint
 FROM pg_constraint c
 WHERE c.conrelid='instance.instance_operations'::regclass AND c.contype='u'
 AND (
  SELECT array_agg(a.attname::text ORDER BY a.attname::text)
  FROM unnest(c.conkey) AS k(attnum)
  JOIN pg_attribute a ON a.attrelid=c.conrelid AND a.attnum=k.attnum
 ) = ARRAY['action','idempotency_key','instance_id','tenant_id']::text[];
 EXECUTE format('ALTER TABLE instance.instance_operations DROP CONSTRAINT %I', key_constraint);
END
$$;

CREATE UNIQUE INDEX instance_operations_internal_key
 ON instance.instance_operations(tenant_id,instance_id,action,idempotency_key)
 WHERE action IN ('create','delete');
CREATE INDEX client_request_receipts_operation
 ON instance.client_request_receipts(tenant_id,operation_id);
CREATE INDEX client_request_receipts_expiry
 ON instance.client_request_receipts(expires_at,receipt_id)
 WHERE retention_policy='TERMINAL_24H' AND expires_at IS NOT NULL;
