-- Trusted VM compute adjustment: permanent internal action keys and the
-- terminal-result work index. Business tables stay vm.* and existing CREATE,
-- OPENING, DELETE rows are untouched.

DROP INDEX IF EXISTS vm.operations_internal_key;

CREATE UNIQUE INDEX operations_internal_key
 ON vm.operations(tenant_id,vm_id,action,idempotency_key)
 WHERE action IN (
  '/vm.v1.VMService/AcceptCreate',
  '/vm.v1.VMService/AcceptDelete',
  '/vm.v1.VMService/AcceptComputeResize',
  '/vm.v1.VMService/AcceptSnapshotRestore'
 );

-- A terminal operation may still need its persisted compute result reported.
-- The partial predicate is exactly the Claim result-only predicate.
CREATE INDEX vm_compute_adjustment_report_work
 ON vm.operations(next_attempt_at)
 WHERE record->'compute_adjustment'->>'outcome' IN ('APPLIED','NOT_APPLIED')
   AND COALESCE(record->'compute_adjustment'->>'outcome_acked','false')='false';
