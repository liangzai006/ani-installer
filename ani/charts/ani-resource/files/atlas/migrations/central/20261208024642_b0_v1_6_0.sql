-- Res central schema at v1.6.0 (c88cc8b86b09b4dbff4a7fce3aa7027e9fa888c8).

CREATE SCHEMA sandbox;

CREATE TABLE sandbox.access_tokens (
    tenant_id uuid NOT NULL,
    sandbox_id uuid NOT NULL,
    token_id uuid NOT NULL,
    idempotency_key text NOT NULL,
    request_digest text NOT NULL,
    claims jsonb NOT NULL,
    revoked_at timestamptz,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL
);

CREATE TABLE sandbox.code_runs (
    tenant_id uuid NOT NULL,
    sandbox_id uuid NOT NULL,
    run_id uuid NOT NULL,
    idempotency_key text NOT NULL,
    request_digest text NOT NULL,
    target jsonb NOT NULL,
    state text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    exit_code integer,
    stdout bytea DEFAULT '\x'::bytea NOT NULL,
    stderr bytea DEFAULT '\x'::bytea NOT NULL,
    truncated boolean DEFAULT false NOT NULL,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    updated_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    CONSTRAINT code_runs_check CHECK (((octet_length(stdout) <= 65536) AND (octet_length(stderr) <= 65536))),
    CONSTRAINT code_runs_state_check CHECK ((state = ANY (ARRAY['accepted'::text, 'dispatching'::text, 'succeeded'::text, 'failed'::text, 'unknown'::text, 'cancelled'::text])))
);

CREATE TABLE sandbox.file_operations (
    tenant_id uuid NOT NULL,
    sandbox_id uuid NOT NULL,
    operation_id uuid NOT NULL,
    idempotency_key text NOT NULL,
    request_digest text NOT NULL,
    target jsonb NOT NULL,
    state text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    result jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    updated_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    CONSTRAINT file_operations_state_check CHECK ((state = ANY (ARRAY['accepted'::text, 'dispatching'::text, 'succeeded'::text, 'failed'::text, 'unknown'::text, 'cancelled'::text])))
);

CREATE TABLE sandbox.operations (
    tenant_id uuid NOT NULL,
    operation_id uuid NOT NULL,
    sandbox_id uuid NOT NULL,
    action text NOT NULL,
    idempotency_key text NOT NULL,
    request_digest text DEFAULT ''::text NOT NULL,
    intent_version bigint NOT NULL,
    state text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL
);

CREATE TABLE sandbox.sandboxes (
    tenant_id uuid NOT NULL,
    sandbox_id uuid NOT NULL,
    instance_id text NOT NULL,
    version bigint NOT NULL,
    desired text NOT NULL,
    observed text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    create_operation_id uuid NOT NULL,
    last_operation_id uuid NOT NULL,
    snapshot jsonb NOT NULL,
    provider_refs jsonb DEFAULT '{}'::jsonb NOT NULL,
    observed_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    updated_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    create_intent_digest text DEFAULT ''::text NOT NULL,
    pending_mutation jsonb,
    CONSTRAINT sandboxes_desired_check CHECK ((desired = ANY (ARRAY['running'::text, 'paused'::text, 'deleted'::text]))),
    CONSTRAINT sandboxes_version_check CHECK ((version > 0))
);

CREATE TABLE sandbox.tenant_space_mutations (
    tenant_id uuid NOT NULL,
    mutation_id uuid NOT NULL,
    kind text NOT NULL,
    outcome text NOT NULL,
    receipt text,
    CONSTRAINT tenant_space_mutations_check CHECK ((((outcome = 'pending'::text) AND (receipt IS NULL)) OR ((outcome <> 'pending'::text) AND (receipt IS NOT NULL) AND ((length(receipt) >= 1) AND (length(receipt) <= 4096))))),
    CONSTRAINT tenant_space_mutations_kind_check CHECK (((length(kind) >= 1) AND (length(kind) <= 64))),
    CONSTRAINT tenant_space_mutations_outcome_check CHECK ((outcome = ANY (ARRAY['pending'::text, 'applied'::text, 'not_sent'::text])))
);

CREATE TABLE sandbox.tenant_spaces (
    tenant_id uuid NOT NULL,
    operation_id uuid NOT NULL,
    phase text NOT NULL,
    namespace_uid text,
    pending_id uuid,
    pending_kind text,
    retry_after timestamptz DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamptz DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT tenant_spaces_check CHECK ((((pending_id IS NULL) AND (pending_kind IS NULL)) OR ((pending_id IS NOT NULL) AND (pending_kind IS NOT NULL) AND ((length(pending_kind) >= 1) AND (length(pending_kind) <= 64))))),
    CONSTRAINT tenant_spaces_check1 CHECK (((phase <> 'closed'::text) OR (pending_id IS NULL))),
    CONSTRAINT tenant_spaces_namespace_uid_check CHECK (((namespace_uid IS NULL) OR ((length(namespace_uid) >= 1) AND (length(namespace_uid) <= 128)))),
    CONSTRAINT tenant_spaces_phase_check CHECK ((phase = ANY (ARRAY['open'::text, 'ready'::text, 'closing'::text, 'closed'::text])))
);

CREATE TABLE sandbox.work (
    tenant_id uuid NOT NULL,
    sandbox_id uuid NOT NULL,
    due_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    lease_owner text DEFAULT ''::text NOT NULL,
    lease_epoch bigint DEFAULT 0 NOT NULL,
    lease_until timestamptz DEFAULT '-infinity'::timestamp with time zone NOT NULL
);

CREATE TABLE sandbox.workspace_bindings (
    tenant_id uuid NOT NULL,
    sandbox_id uuid NOT NULL,
    namespace text NOT NULL,
    pvc_name text NOT NULL,
    pvc_uid text DEFAULT ''::text NOT NULL,
    cleanup_receipt text DEFAULT ''::text NOT NULL
);

ALTER TABLE ONLY sandbox.access_tokens
    ADD CONSTRAINT access_tokens_pkey PRIMARY KEY (tenant_id, token_id);

ALTER TABLE ONLY sandbox.access_tokens
    ADD CONSTRAINT access_tokens_tenant_id_sandbox_id_idempotency_key_key UNIQUE (tenant_id, sandbox_id, idempotency_key);

ALTER TABLE ONLY sandbox.code_runs
    ADD CONSTRAINT code_runs_pkey PRIMARY KEY (tenant_id, run_id);

ALTER TABLE ONLY sandbox.code_runs
    ADD CONSTRAINT code_runs_tenant_id_sandbox_id_idempotency_key_key UNIQUE (tenant_id, sandbox_id, idempotency_key);

ALTER TABLE ONLY sandbox.file_operations
    ADD CONSTRAINT file_operations_pkey PRIMARY KEY (tenant_id, operation_id);

ALTER TABLE ONLY sandbox.file_operations
    ADD CONSTRAINT file_operations_tenant_id_sandbox_id_idempotency_key_key UNIQUE (tenant_id, sandbox_id, idempotency_key);

ALTER TABLE ONLY sandbox.operations
    ADD CONSTRAINT operations_pkey PRIMARY KEY (tenant_id, operation_id);

ALTER TABLE ONLY sandbox.operations
    ADD CONSTRAINT operations_tenant_id_sandbox_id_action_idempotency_key_key UNIQUE (tenant_id, sandbox_id, action, idempotency_key);

ALTER TABLE ONLY sandbox.sandboxes
    ADD CONSTRAINT sandboxes_pkey PRIMARY KEY (tenant_id, sandbox_id);

ALTER TABLE ONLY sandbox.sandboxes
    ADD CONSTRAINT sandboxes_tenant_id_create_operation_id_key UNIQUE (tenant_id, create_operation_id);

ALTER TABLE ONLY sandbox.tenant_space_mutations
    ADD CONSTRAINT tenant_space_mutations_pkey PRIMARY KEY (tenant_id, mutation_id);

ALTER TABLE ONLY sandbox.tenant_spaces
    ADD CONSTRAINT tenant_spaces_operation_id_key UNIQUE (operation_id);

ALTER TABLE ONLY sandbox.tenant_spaces
    ADD CONSTRAINT tenant_spaces_pkey PRIMARY KEY (tenant_id);

ALTER TABLE ONLY sandbox.work
    ADD CONSTRAINT work_pkey PRIMARY KEY (tenant_id, sandbox_id);

ALTER TABLE ONLY sandbox.workspace_bindings
    ADD CONSTRAINT workspace_bindings_pkey PRIMARY KEY (tenant_id, sandbox_id);

CREATE INDEX sandbox_instance_created ON sandbox.sandboxes USING btree (tenant_id, instance_id, created_at DESC);

CREATE INDEX sandbox_tenant_created ON sandbox.sandboxes USING btree (tenant_id, created_at DESC, sandbox_id DESC);

CREATE INDEX sandbox_work_due ON sandbox.work USING btree (due_at, lease_until);

ALTER TABLE ONLY sandbox.access_tokens
    ADD CONSTRAINT access_tokens_tenant_id_sandbox_id_fkey FOREIGN KEY (tenant_id, sandbox_id) REFERENCES sandbox.sandboxes(tenant_id, sandbox_id);

ALTER TABLE ONLY sandbox.code_runs
    ADD CONSTRAINT code_runs_tenant_id_sandbox_id_fkey FOREIGN KEY (tenant_id, sandbox_id) REFERENCES sandbox.sandboxes(tenant_id, sandbox_id);

ALTER TABLE ONLY sandbox.file_operations
    ADD CONSTRAINT file_operations_tenant_id_sandbox_id_fkey FOREIGN KEY (tenant_id, sandbox_id) REFERENCES sandbox.sandboxes(tenant_id, sandbox_id);

ALTER TABLE ONLY sandbox.operations
    ADD CONSTRAINT operations_tenant_id_sandbox_id_fkey FOREIGN KEY (tenant_id, sandbox_id) REFERENCES sandbox.sandboxes(tenant_id, sandbox_id);

ALTER TABLE ONLY sandbox.tenant_space_mutations
    ADD CONSTRAINT tenant_space_mutations_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES sandbox.tenant_spaces(tenant_id);

ALTER TABLE ONLY sandbox.work
    ADD CONSTRAINT work_tenant_id_sandbox_id_fkey FOREIGN KEY (tenant_id, sandbox_id) REFERENCES sandbox.sandboxes(tenant_id, sandbox_id);

ALTER TABLE ONLY sandbox.workspace_bindings
    ADD CONSTRAINT workspace_bindings_tenant_id_sandbox_id_fkey FOREIGN KEY (tenant_id, sandbox_id) REFERENCES sandbox.sandboxes(tenant_id, sandbox_id);
