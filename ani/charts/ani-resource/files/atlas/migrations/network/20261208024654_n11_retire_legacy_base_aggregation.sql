-- Source: migrations/0044_retire_legacy_base_aggregation.sql.

ALTER TABLE network_connectivity_rollout DROP COLUMN legacy_aggregation_enabled;
