-- Source: migrations/tenantspace/domain.sql.

-- Per-acceptance-database lifecycle fence and domain command journal.
--
-- Every domain applies this same structure inside its own database. The
-- original resource/command acceptance for that domain shares this local
-- transaction boundary; there is no cross-database foreign key or transaction.
CREATE SCHEMA IF NOT EXISTS tenantspace;

CREATE TABLE IF NOT EXISTS tenantspace.domain_fences (
    domain_code text NOT NULL,
    resource_tenant_id uuid NOT NULL,
    scope_key text NOT NULL,
    state text NOT NULL DEFAULT 'OPEN',
    close_operation_id uuid,
    disposition text,
    retention_ref text,
    retention_until timestamptz,
    updated_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    PRIMARY KEY (domain_code, resource_tenant_id, scope_key),
    CHECK (state IN ('OPEN', 'CLOSING', 'CLOSED')),
    CHECK (disposition IS NULL OR disposition IN ('RETAIN', 'PURGE'))
);

CREATE TABLE IF NOT EXISTS tenantspace.domain_commands (
    subcommand_id uuid PRIMARY KEY,
    parent_command_id uuid NOT NULL,
    domain_code text NOT NULL,
    resource_tenant_id uuid NOT NULL,
    scope_key text NOT NULL,
    operation_id uuid NOT NULL,
    action text NOT NULL,
    component_code text NOT NULL,
    request_payload jsonb NOT NULL,
    request_digest bytea NOT NULL,
    phase text NOT NULL,
    stage text NOT NULL,
    owner_operation_id text,
    effect text,
    result_ref text,
    reason_code text,
    reason_message text,
    closed_by_operation_id uuid,
    terminated_at timestamptz,
    retryable boolean NOT NULL DEFAULT false,
    observed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    lease_owner text,
    lease_until timestamptz,
    lease_generation bigint NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    UNIQUE (parent_command_id, domain_code, action),
    CHECK (octet_length(request_digest) = 32),
    CHECK (phase IN ('ACCEPTED', 'RUNNING', 'SUCCEEDED', 'BLOCKED', 'REVIEW', 'TERMINATED')),
    CHECK (effect IS NULL OR effect IN ('PREPARED', 'FENCED', 'DRAINED', 'RETAINED', 'RETIRED', 'SETTLED')),
    CHECK (
        phase <> 'TERMINATED'
        OR (closed_by_operation_id IS NOT NULL AND terminated_at IS NOT NULL
            AND result_ref IS NOT NULL AND effect IS NULL AND retryable = false
            AND reason_code = 'PREPARATION_TERMINATED_BY_CLOSE')
    ),
    CHECK (phase = 'TERMINATED' OR (closed_by_operation_id IS NULL AND terminated_at IS NULL))
);

CREATE INDEX IF NOT EXISTS domain_commands_due_idx
    ON tenantspace.domain_commands (next_attempt_at)
    WHERE phase IN ('ACCEPTED', 'RUNNING');
