-- Container offline resize: independently versioned current compute, the
-- result outbox and runtime grants. Original snapshot.Spec remains unchanged.

ALTER TABLE instance.instances ADD COLUMN current_compute jsonb NULL;
ALTER TABLE instance.instances ADD COLUMN compute_revision bigint NOT NULL DEFAULT 0;
ALTER TABLE instance.instances ADD CONSTRAINT current_compute_revision_ck CHECK (
  (current_compute IS NULL AND compute_revision = 0)
  OR (current_compute IS NOT NULL AND jsonb_typeof(current_compute) = 'object' AND compute_revision >= 1)
);

-- Backfill complete creation records from the frozen snapshot only. A DELETE
-- first tombstone has no complete CREATE and stays NULL/0.
UPDATE instance.instances AS target
SET current_compute = jsonb_build_object(
      'preset_id', source.snapshot->'Spec'->'PresetID',
      'preset_name', COALESCE(source.snapshot->'Spec'->'PresetName', '""'::jsonb),
      'preset_code', COALESCE(source.snapshot->'Spec'->'PresetCode', '""'::jsonb),
      'compute_type', source.snapshot->'Spec'->'compute_type',
      'cpu', source.snapshot->'Spec'->'CPU',
      'memory', source.snapshot->'Spec'->'Memory',
      'gpu', COALESCE(source.snapshot->'Spec'->'GPU', '{}'::jsonb),
      'gpu_summary', COALESCE(source.snapshot->'Spec'->'GPUSummary', 'null'::jsonb),
      'managed_gpu_annotation_keys', (
        SELECT COALESCE(jsonb_agg(key ORDER BY key), '[]'::jsonb)
        FROM (
          SELECT jsonb_object_keys(CASE WHEN jsonb_typeof(source.snapshot->'Spec'->'GPU'->'Annotations') = 'object' THEN source.snapshot->'Spec'->'GPU'->'Annotations' ELSE '{}'::jsonb END) AS key
          UNION
          SELECT 'scheduling.volcano.sh/queue-name'
          WHERE COALESCE(source.snapshot->'Spec'->'GPU'->>'Queue', '') <> ''
          UNION
          SELECT 'accelerator.ani.io/execution-digest'
          WHERE COALESCE(source.snapshot->'Spec'->'GPU'->>'Digest', '') <> ''
        ) AS managed_keys
      )
    ),
    compute_revision = 1
FROM instance.instances AS source
WHERE target.tenant_id = source.tenant_id
  AND target.instance_id = source.instance_id
  AND target.create_request_hash <> ''
  AND target.current_compute IS NULL
  AND target.compute_revision = 0;

CREATE TABLE instance.instance_resize_result_outbox (
  tenant_id uuid NOT NULL,
  resize_operation_id uuid NOT NULL,
  instance_id uuid NOT NULL,
  original_create_operation_id uuid NOT NULL,
  request_digest text NOT NULL,
  outcome text NOT NULL,
  applied_compute_revision bigint NOT NULL,
  reason text NOT NULL DEFAULT '',
  decided_at timestamptz NOT NULL,
  accepted_at timestamptz NOT NULL,
  acknowledged_at timestamptz NULL,
  next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  telemetry_context jsonb NULL,
  PRIMARY KEY (tenant_id, resize_operation_id),
  CONSTRAINT instance_resize_result_outcome_ck CHECK (
    (outcome = 'APPLIED' AND applied_compute_revision >= 1)
    OR (outcome = 'NOT_APPLIED' AND applied_compute_revision = 0)
  )
);
CREATE INDEX instance_resize_result_outbox_due
  ON instance.instance_resize_result_outbox (next_attempt_at, resize_operation_id)
  WHERE acknowledged_at IS NULL;

GRANT SELECT, INSERT, UPDATE ON TABLE instance.instance_resize_result_outbox
TO "{{ .runtime_role_identifier }}";
