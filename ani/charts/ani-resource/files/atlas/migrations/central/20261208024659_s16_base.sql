-- Source: migrations/tenantspace/001_base.sql.

-- Central tenant-space command library.
--
-- This migration is applied to the database that already owns the original
-- sandbox.tenant_spaces registration. It is not a second space directory and
-- does not move the original table. S1 reserves the permanent-close columns
-- and constraints; it does not write the S3 bytea/close terminal states until
-- the close workflow is deployed.
CREATE SCHEMA IF NOT EXISTS tenantspace;

CREATE TABLE IF NOT EXISTS tenantspace.commands (
    command_id uuid PRIMARY KEY,
    resource_tenant_id uuid NOT NULL,
    operation_id uuid NOT NULL,
    scope_key text NOT NULL,
    component_code text NOT NULL,
    action text NOT NULL,
    request_digest bytea NOT NULL,
    request_payload jsonb,
    prepare_method text,
    cancelled_at timestamptz,
    cancelled_command_bytes bytea,
    closed_by_operation_id uuid,
    terminated_at timestamptz,
    target_revision bigint,
    applied_revision bigint,
    phase text NOT NULL,
    stage text NOT NULL,
    effect text,
    result_ref text,
    reason_code text,
    reason_message text,
    retryable boolean NOT NULL DEFAULT false,
    lease_owner text,
    lease_until timestamptz,
    lease_generation bigint NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    created_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    observed_at timestamptz,
    CHECK (octet_length(request_digest) = 32),
    CHECK (target_revision IS NULL OR target_revision > 0),
    CHECK (applied_revision IS NULL OR applied_revision > 0),
    CHECK (phase IN ('ACCEPTED', 'RUNNING', 'SUCCEEDED', 'BLOCKED', 'REVIEW', 'CANCELLED', 'TERMINATED')),
    CHECK (effect IS NULL OR effect IN ('PREPARED', 'FENCED', 'DRAINED', 'RETAINED', 'RETIRED', 'SETTLED')),
    CHECK (
        (phase = 'CANCELLED' AND prepare_method IS NOT NULL AND cancelled_at IS NOT NULL
         AND request_payload IS NULL AND cancelled_command_bytes IS NOT NULL
         AND effect IS NULL AND applied_revision IS NULL AND target_revision IS NULL
         AND reason_code = 'COMMAND_CANCELLED_BEFORE_ACCEPTANCE')
        OR
        (phase <> 'CANCELLED' AND request_payload IS NOT NULL
         AND cancelled_at IS NULL AND cancelled_command_bytes IS NULL)
    ),
    CHECK (
        phase <> 'TERMINATED'
        OR (closed_by_operation_id IS NOT NULL AND terminated_at IS NOT NULL
            AND result_ref IS NOT NULL AND effect IS NULL AND retryable = false
            AND cancelled_at IS NULL AND cancelled_command_bytes IS NULL
            AND reason_code = 'PREPARATION_TERMINATED_BY_CLOSE')
    ),
    CHECK (phase = 'TERMINATED' OR (closed_by_operation_id IS NULL AND terminated_at IS NULL))
);

CREATE INDEX IF NOT EXISTS commands_due_idx
    ON tenantspace.commands (phase, next_attempt_at)
    WHERE phase IN ('ACCEPTED', 'RUNNING');
CREATE INDEX IF NOT EXISTS commands_tenant_idx
    ON tenantspace.commands (resource_tenant_id, scope_key, component_code, created_at DESC);

CREATE TABLE IF NOT EXISTS tenantspace.command_targets (
    parent_command_id uuid NOT NULL REFERENCES tenantspace.commands(command_id) ON DELETE RESTRICT,
    domain_code text NOT NULL,
    domain_scope_key text NOT NULL,
    subcommand_id uuid UNIQUE NOT NULL,
    action text NOT NULL,
    request_payload jsonb NOT NULL,
    request_digest bytea NOT NULL,
    phase text,
    effect text,
    reason_code text,
    result_ref text,
    closed_by_operation_id uuid,
    terminated_at timestamptz,
    observed_at timestamptz,
    attempt_count bigint NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    lease_owner text,
    lease_until timestamptz,
    lease_generation bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (parent_command_id, domain_code, action),
    CHECK (octet_length(request_digest) = 32),
    CHECK (phase IS NULL OR phase IN ('ACCEPTED', 'RUNNING', 'SUCCEEDED', 'BLOCKED', 'REVIEW', 'TERMINATED')),
    CHECK (effect IS NULL OR effect IN ('PREPARED', 'FENCED', 'DRAINED', 'RETAINED', 'RETIRED', 'SETTLED')),
    CHECK (
        phase <> 'TERMINATED'
        OR (closed_by_operation_id IS NOT NULL AND terminated_at IS NOT NULL
            AND result_ref IS NOT NULL AND effect IS NULL
            AND reason_code = 'PREPARATION_TERMINATED_BY_CLOSE')
    ),
    CHECK (phase = 'TERMINATED' OR (closed_by_operation_id IS NULL AND terminated_at IS NULL))
);

CREATE INDEX IF NOT EXISTS command_targets_due_idx
    ON tenantspace.command_targets (next_attempt_at)
    WHERE phase IS NULL OR phase IN ('ACCEPTED', 'RUNNING');
