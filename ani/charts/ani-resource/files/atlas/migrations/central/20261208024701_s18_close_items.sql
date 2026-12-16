-- Source: migrations/tenantspace/close_items.sql.

-- Per-domain close item tracking for the permanent tenant close.
--
-- The same structure is installed in every original acceptance database that
-- owns compute assets (INSTANCE and BASE_SANDBOX for S3-RES-COMPUTE). Each
-- domain writes only its own rows; there is no cross-database foreign key or
-- join. A row is a tracking snapshot of one original owner operation, never a
-- replacement for the original resource state table.
CREATE TABLE IF NOT EXISTS tenantspace.close_items (
    subcommand_id uuid NOT NULL REFERENCES tenantspace.domain_commands(subcommand_id) ON DELETE RESTRICT,
    item_kind text NOT NULL,
    item_id text NOT NULL,
    parent_command_id uuid NOT NULL,
    domain_code text NOT NULL,
    resource_tenant_id uuid NOT NULL,
    original_operation_id uuid,
    child_operation_id uuid,
    cluster_id text,
    namespace_name text,
    namespace_uid text,
    object_uid text,
    stage text NOT NULL,
    terminal_effect text,
    reason_code text,
    updated_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    PRIMARY KEY (subcommand_id, item_kind, item_id)
);

CREATE INDEX IF NOT EXISTS close_items_resource_idx
    ON tenantspace.close_items (resource_tenant_id, item_kind, item_id);

CREATE INDEX IF NOT EXISTS close_items_stage_idx
    ON tenantspace.close_items (subcommand_id, stage);
