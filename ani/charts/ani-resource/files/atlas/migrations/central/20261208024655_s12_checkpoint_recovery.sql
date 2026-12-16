-- Source: migrations/sandbox/020_checkpoint_recovery.sql.

ALTER TABLE sandbox.checkpoints ADD COLUMN mutation_plan text NOT NULL DEFAULT '';

-- A ready transfer has handed its Bound PVC to the target Sandbox.
UPDATE sandbox.checkpoint_transfers SET source_released=true WHERE state='ready' AND NOT source_released;
