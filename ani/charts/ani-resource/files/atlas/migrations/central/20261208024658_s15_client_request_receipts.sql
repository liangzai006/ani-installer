-- Source: migrations/sandbox/023_client_request_receipts.sql.

ALTER TABLE sandbox.checkpoint_transfer_rejections
 ADD COLUMN receipt_id uuid NOT NULL DEFAULT gen_random_uuid();

CREATE TABLE sandbox.client_request_receipts (
 receipt_id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 tenant_id uuid NOT NULL,
 request_kind text NOT NULL CHECK(request_kind IN ('lifecycle:pause','lifecycle:resume','lifecycle:delete','checkpoint_create','checkpoint_restore')),
 sandbox_id uuid NOT NULL,
 client_key text NOT NULL,
 request_digest text NOT NULL,
 operation_id uuid NOT NULL,
 result_id uuid NOT NULL,
 result_kind text NOT NULL CHECK(result_kind IN ('operation','checkpoint','transfer','restore_rejection')),
 retention_policy text NOT NULL,
 accepted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 terminal_at timestamptz,
 expires_at timestamptz,
 UNIQUE(tenant_id,request_kind,sandbox_id,client_key),
 FOREIGN KEY(tenant_id,sandbox_id) REFERENCES sandbox.sandboxes(tenant_id,sandbox_id),
 CHECK (
  (retention_policy='LEGACY_PERMANENT' AND terminal_at IS NULL AND expires_at IS NULL) OR
  (retention_policy='TERMINAL_24H' AND (
   (terminal_at IS NULL AND expires_at IS NULL) OR
   (terminal_at IS NOT NULL AND expires_at IS NOT NULL AND terminal_at>=accepted_at AND expires_at=terminal_at+interval '24 hours')
  ))
 )
);

INSERT INTO sandbox.client_request_receipts
 (tenant_id,request_kind,sandbox_id,client_key,request_digest,operation_id,result_id,result_kind,retention_policy,accepted_at)
SELECT tenant_id,'lifecycle:'||action,sandbox_id,idempotency_key,request_digest,operation_id,operation_id,'operation','LEGACY_PERMANENT',created_at
 FROM sandbox.operations WHERE action IN ('pause','resume','delete')
UNION ALL
SELECT tenant_id,'checkpoint_create',sandbox_id,idempotency_key,request_digest,operation_id,checkpoint_id,'checkpoint','LEGACY_PERMANENT',created_at
 FROM sandbox.checkpoints
UNION ALL
SELECT tenant_id,'checkpoint_restore',target_sandbox_id,idempotency_key,request_digest,operation_id,transfer_id,'transfer','LEGACY_PERMANENT',created_at
 FROM sandbox.checkpoint_transfers WHERE kind='restore'
UNION ALL
SELECT tenant_id,'checkpoint_restore',target_sandbox_id,idempotency_key,request_digest,operation_id,receipt_id,'restore_rejection','LEGACY_PERMANENT',created_at
 FROM sandbox.checkpoint_transfer_rejections WHERE kind='restore';

DO $$
DECLARE key_constraint text;
DECLARE key_scope record;
BEGIN
 FOR key_scope IN SELECT * FROM (VALUES
  ('sandbox.operations','u',ARRAY['action','idempotency_key','sandbox_id','tenant_id']::text[]),
  ('sandbox.checkpoints','u',ARRAY['idempotency_key','sandbox_id','tenant_id']::text[]),
  ('sandbox.checkpoint_transfers','u',ARRAY['idempotency_key','kind','target_sandbox_id','tenant_id']::text[]),
  ('sandbox.checkpoint_transfer_rejections','p',ARRAY['idempotency_key','kind','target_sandbox_id','tenant_id']::text[])
 ) AS keys(table_name,constraint_type,columns)
 LOOP
  SELECT c.conname INTO STRICT key_constraint
  FROM pg_constraint c
  WHERE c.conrelid=key_scope.table_name::regclass AND c.contype::text=key_scope.constraint_type
    AND (SELECT array_agg(a.attname::text ORDER BY a.attname::text)
         FROM unnest(c.conkey) AS k(attnum)
         JOIN pg_attribute a ON a.attrelid=c.conrelid AND a.attnum=k.attnum) = key_scope.columns;
  EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I', key_scope.table_name::regclass, key_constraint);
 END LOOP;
END
$$;

ALTER TABLE sandbox.checkpoint_transfer_rejections ADD PRIMARY KEY(receipt_id);
CREATE UNIQUE INDEX sandbox_operation_internal_key
 ON sandbox.operations(tenant_id,sandbox_id,action,idempotency_key) WHERE action IN ('create','checkpoint_clone');
CREATE UNIQUE INDEX sandbox_checkpoint_transfer_internal_key
 ON sandbox.checkpoint_transfers(tenant_id,target_sandbox_id,kind,idempotency_key) WHERE kind='clone';
CREATE UNIQUE INDEX sandbox_checkpoint_rejection_internal_key
 ON sandbox.checkpoint_transfer_rejections(tenant_id,target_sandbox_id,kind,idempotency_key) WHERE kind='clone';
CREATE INDEX client_request_receipts_operation ON sandbox.client_request_receipts(tenant_id,operation_id);
CREATE INDEX client_request_receipts_expiry ON sandbox.client_request_receipts(expires_at,receipt_id)
 WHERE retention_policy='TERMINAL_24H' AND expires_at IS NOT NULL;
