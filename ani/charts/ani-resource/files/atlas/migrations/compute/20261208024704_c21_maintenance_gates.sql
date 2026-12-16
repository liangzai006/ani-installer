-- Source: migrations/tenantspace/maintenance_gates.sql.

-- Per-domain S4 owner maintenance gate.
--
-- The row is the current hold for one component/scope. It is independent from
-- the permanent domain_fences row: End maintenance only changes this table and
-- never reopens a permanently closing/closed tenant.
CREATE TABLE IF NOT EXISTS tenantspace.maintenance_gates (
    domain_code text NOT NULL,
    tenant_id uuid NOT NULL,
    component_code text NOT NULL,
    scope_key text NOT NULL,
    maintenance_command_id uuid NOT NULL,
    state text NOT NULL,
    affected_actions text[] NOT NULL,
    reason_code text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    released_at timestamptz,
    PRIMARY KEY (domain_code, tenant_id, component_code, scope_key),
    CHECK (state IN ('HELD', 'RELEASED')),
    CHECK (state = 'RELEASED' OR released_at IS NULL),
    CHECK (state <> 'RELEASED' OR released_at IS NOT NULL)
);

CREATE INDEX IF NOT EXISTS maintenance_gates_command_idx
    ON tenantspace.maintenance_gates (maintenance_command_id);
