-- Source: migrations/vm/014_client_request_receipts.sql.

ALTER TABLE vm.operations ADD COLUMN terminal_at timestamptz;

CREATE TABLE vm.client_request_receipts (
 receipt_id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 tenant_id uuid NOT NULL,
 vm_id uuid NOT NULL,
 action text NOT NULL,
 client_key text NOT NULL,
 request_digest text NOT NULL,
 operation_id uuid NOT NULL,
 retention_policy text NOT NULL,
 accepted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 terminal_at timestamptz,
 expires_at timestamptz,
 UNIQUE(tenant_id,vm_id,action,client_key),
 FOREIGN KEY(tenant_id,operation_id) REFERENCES vm.operations(tenant_id,id),
 CHECK (
  (retention_policy='LEGACY_PERMANENT' AND terminal_at IS NULL AND expires_at IS NULL) OR
  (retention_policy='TERMINAL_24H' AND (
   (terminal_at IS NULL AND expires_at IS NULL) OR
   (terminal_at IS NOT NULL AND expires_at IS NOT NULL AND terminal_at>=accepted_at AND expires_at=terminal_at+interval '24 hours')
  ))
 )
);

INSERT INTO vm.client_request_receipts
 (tenant_id,vm_id,action,client_key,request_digest,operation_id,retention_policy,accepted_at)
SELECT tenant_id,vm_id,action,idempotency_key,request_digest,id,'LEGACY_PERMANENT',created_at
FROM vm.operations
WHERE action NOT IN ('/vm.v1.VMService/AcceptCreate','/vm.v1.VMService/AcceptDelete');

DO $$
DECLARE key_constraint text;
BEGIN
 SELECT c.conname INTO STRICT key_constraint
 FROM pg_constraint c
 WHERE c.conrelid='vm.operations'::regclass AND c.contype='u'
 AND (
  SELECT array_agg(a.attname::text ORDER BY a.attname::text)
  FROM unnest(c.conkey) AS k(attnum)
  JOIN pg_attribute a ON a.attrelid=c.conrelid AND a.attnum=k.attnum
 ) = ARRAY['action','idempotency_key','tenant_id','vm_id']::text[];
 EXECUTE format('ALTER TABLE vm.operations DROP CONSTRAINT %I', key_constraint);
END
$$;

CREATE UNIQUE INDEX operations_internal_key
 ON vm.operations(tenant_id,vm_id,action,idempotency_key)
 WHERE action IN ('/vm.v1.VMService/AcceptCreate','/vm.v1.VMService/AcceptDelete');
CREATE INDEX client_request_receipts_operation
 ON vm.client_request_receipts(tenant_id,operation_id);
CREATE INDEX client_request_receipts_expiry
 ON vm.client_request_receipts(expires_at,receipt_id)
 WHERE retention_policy='TERMINAL_24H' AND expires_at IS NOT NULL;
