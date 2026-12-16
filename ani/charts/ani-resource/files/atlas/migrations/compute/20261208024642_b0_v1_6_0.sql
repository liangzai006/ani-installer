-- Res compute schema at v1.6.0 (c88cc8b86b09b4dbff4a7fce3aa7027e9fa888c8).

CREATE SCHEMA compute;

CREATE SCHEMA instance;

CREATE SCHEMA vm;

CREATE FUNCTION vm.schedule_observation() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
 IF TG_OP='INSERT' THEN
  INSERT INTO vm.observation_work(tenant_id,vm_id) VALUES(NEW.tenant_id,NEW.id);
 ELSIF NEW.version IS DISTINCT FROM OLD.version
    OR NEW.closing IS DISTINCT FROM OLD.closing
    OR NEW.current_configuration #> '{Native}' IS DISTINCT FROM OLD.current_configuration #> '{Native}' THEN
  INSERT INTO vm.observation_work(tenant_id,vm_id) VALUES(NEW.tenant_id,NEW.id)
  ON CONFLICT(tenant_id,vm_id) DO UPDATE SET
   notification_generation=vm.observation_work.notification_generation+1,
   next_attempt_at=GREATEST(vm.observation_work.not_before,LEAST(vm.observation_work.next_attempt_at,now()));
 END IF;
 RETURN NEW;
END;
$$;

CREATE TABLE compute.presets (
    id uuid NOT NULL,
    code text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    compute_type text NOT NULL,
    cpu_millis bigint NOT NULL,
    memory_mib bigint NOT NULL,
    enabled boolean DEFAULT false NOT NULL,
    gpu jsonb,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    updated_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    created_by text NOT NULL,
    updated_by text NOT NULL,
    CONSTRAINT presets_code_check CHECK ((code ~ '^[a-z][a-z0-9-]{0,63}$'::text)),
    CONSTRAINT presets_compute_type_check CHECK ((compute_type = ANY (ARRAY['cpu'::text, 'gpu'::text]))),
    CONSTRAINT presets_cpu_millis_check CHECK ((cpu_millis > 0)),
    CONSTRAINT presets_created_by_check CHECK ((length(created_by) > 0)),
    CONSTRAINT presets_description_check CHECK ((length(description) <= 1024)),
    CONSTRAINT presets_memory_mib_check CHECK (((memory_mib > 0) AND (memory_mib <= '8796093022207'::bigint))),
    CONSTRAINT presets_name_check CHECK (((length(btrim(name)) > 0) AND (length(name) <= 128))),
    CONSTRAINT presets_updated_by_check CHECK ((length(updated_by) > 0))
);

CREATE TABLE instance.borrowed_pvc_guards (
    cluster_id uuid NOT NULL,
    namespace text NOT NULL,
    pvc_name text NOT NULL,
    tenant_id uuid NOT NULL,
    guard_epoch bigint DEFAULT 0 NOT NULL,
    ticket_id uuid,
    target_uid text DEFAULT ''::text NOT NULL,
    phase text DEFAULT 'completed'::text NOT NULL,
    write_started boolean DEFAULT false NOT NULL,
    lease_owner text DEFAULT ''::text NOT NULL,
    lease_epoch bigint DEFAULT 0 NOT NULL,
    lease_until timestamptz DEFAULT '-infinity'::timestamp with time zone NOT NULL,
    retry_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    last_write_outcome text DEFAULT ''::text NOT NULL,
    last_observation jsonb,
    last_reason text DEFAULT ''::text NOT NULL,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    updated_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    CONSTRAINT borrowed_pvc_guards_check CHECK ((((ticket_id IS NULL) AND (target_uid = ''::text) AND (phase = 'completed'::text)) OR ((ticket_id IS NOT NULL) AND (target_uid <> ''::text)))),
    CONSTRAINT borrowed_pvc_guards_guard_epoch_check CHECK ((guard_epoch >= 0)),
    CONSTRAINT borrowed_pvc_guards_phase_check CHECK ((phase = ANY (ARRAY['reserved'::text, 'deleting'::text, 'observing'::text, 'completed'::text, 'cancelled'::text])))
);

CREATE TABLE instance.borrowed_volume_references (
    tenant_id uuid NOT NULL,
    instance_id uuid NOT NULL,
    mount_path text NOT NULL,
    cluster_id uuid NOT NULL,
    namespace text NOT NULL,
    pvc_name text NOT NULL,
    pvc_uid text NOT NULL,
    read_only boolean NOT NULL,
    ownership text DEFAULT 'borrowed'::text NOT NULL,
    state text DEFAULT 'active'::text NOT NULL,
    reference_generation bigint DEFAULT 1 NOT NULL,
    operation_id uuid,
    intent_version bigint,
    CONSTRAINT borrowed_volume_references_ownership_check CHECK ((ownership = 'borrowed'::text)),
    CONSTRAINT borrowed_volume_references_pvc_uid_check CHECK ((pvc_uid <> ''::text)),
    CONSTRAINT borrowed_volume_references_reference_generation_check CHECK ((reference_generation > 0)),
    CONSTRAINT borrowed_volume_references_state_check CHECK ((state = ANY (ARRAY['pending'::text, 'active'::text, 'retiring'::text, 'released'::text])))
);

CREATE TABLE instance.gpu_cutover_audit (
    tenant_id uuid NOT NULL,
    instance_id uuid NOT NULL,
    original_snapshot jsonb NOT NULL,
    archived_at timestamptz DEFAULT clock_timestamp() NOT NULL
);

CREATE TABLE instance.instance_operations (
    tenant_id uuid NOT NULL,
    operation_id uuid NOT NULL,
    instance_id uuid NOT NULL,
    action text NOT NULL,
    idempotency_key text NOT NULL,
    request_hash text NOT NULL,
    version bigint NOT NULL,
    ack jsonb NOT NULL,
    state text DEFAULT 'accepted'::text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    external_result jsonb,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    execution jsonb,
    CONSTRAINT instance_execution_object CHECK (((execution IS NULL) OR ((jsonb_typeof(execution) = 'object'::text) AND ((execution ->> 'schema_version'::text) = '1'::text))))
);

CREATE TABLE instance.instance_quota_release_outbox (
    tenant_id uuid NOT NULL,
    instance_id uuid NOT NULL,
    event_id uuid NOT NULL,
    original_create_operation_id uuid NOT NULL,
    archived_charges jsonb,
    acknowledged boolean DEFAULT false NOT NULL,
    reason text DEFAULT 'RESOURCE_RELEASED'::text NOT NULL,
    cleanup_completed_at timestamptz,
    cleanup_version bigint,
    next_attempt_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    CONSTRAINT instance_quota_release_outbox_cleanup_version_check CHECK ((cleanup_version > 0)),
    CONSTRAINT instance_quota_release_outbox_reason_check CHECK ((reason = ANY (ARRAY['RESOURCE_RELEASED'::text, 'ABORTED_CLEANED'::text]))),
    CONSTRAINT owner_cleanup_release_fact CHECK (((cleanup_completed_at IS NULL) = (cleanup_version IS NULL)))
);

CREATE TABLE instance.instance_work (
    tenant_id uuid NOT NULL,
    instance_id uuid NOT NULL,
    due_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    lease_owner text DEFAULT ''::text NOT NULL,
    lease_epoch bigint DEFAULT 0 NOT NULL,
    lease_until timestamptz DEFAULT '-infinity'::timestamp with time zone NOT NULL
);

CREATE TABLE instance.instances (
    tenant_id uuid NOT NULL,
    instance_id uuid NOT NULL,
    create_operation_id uuid NOT NULL,
    create_request_hash text NOT NULL,
    version bigint NOT NULL,
    desired text NOT NULL,
    snapshot jsonb NOT NULL,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    updated_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    current_mounts jsonb DEFAULT '[]'::jsonb NOT NULL,
    mounts_initialized boolean DEFAULT false NOT NULL,
    applied_mount_version bigint DEFAULT 0 NOT NULL,
    runtime_desired text NOT NULL,
    recovery_fence jsonb,
    CONSTRAINT applied_mount_version_range CHECK (((applied_mount_version >= 0) AND (applied_mount_version <= version))),
    CONSTRAINT current_mounts_array CHECK ((jsonb_typeof(current_mounts) = 'array'::text)),
    CONSTRAINT instances_desired_check CHECK ((desired = ANY (ARRAY['running'::text, 'stopped'::text, 'deleted'::text]))),
    CONSTRAINT instances_version_check CHECK ((version > 0)),
    CONSTRAINT recovery_fence_object CHECK (((recovery_fence IS NULL) OR (jsonb_typeof(recovery_fence) = 'object'::text))),
    CONSTRAINT runtime_desired_state CHECK ((runtime_desired = ANY (ARRAY['running'::text, 'stopped'::text, 'deleted'::text])))
);

CREATE TABLE instance.network_submissions (
    tenant_id uuid NOT NULL,
    instance_id uuid NOT NULL,
    submission_id uuid NOT NULL,
    request_key text NOT NULL,
    generation bigint NOT NULL,
    snapshot_revision bigint NOT NULL,
    state text NOT NULL,
    attachment_id text DEFAULT ''::text NOT NULL,
    finalization_id uuid,
    snapshot jsonb NOT NULL,
    updated_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    CONSTRAINT network_submissions_check CHECK (((state = 'open'::text) = (finalization_id IS NULL))),
    CONSTRAINT network_submissions_generation_check CHECK ((generation > 0)),
    CONSTRAINT network_submissions_request_key_check CHECK ((length(request_key) > 0)),
    CONSTRAINT network_submissions_snapshot_check CHECK ((jsonb_typeof(snapshot) = 'object'::text)),
    CONSTRAINT network_submissions_snapshot_revision_check CHECK ((snapshot_revision > 0)),
    CONSTRAINT network_submissions_state_check CHECK ((state = ANY (ARRAY['open'::text, 'closing'::text, 'closed'::text]))),
    CONSTRAINT network_submissions_submission_id_check CHECK ((submission_id <> '00000000-0000-0000-0000-000000000000'::uuid))
);

CREATE TABLE instance.workspace_bindings (
    tenant_id uuid NOT NULL,
    instance_id uuid NOT NULL,
    namespace text NOT NULL,
    pvc_name text NOT NULL,
    pvc_uid text DEFAULT ''::text NOT NULL,
    cleanup_state text DEFAULT 'pending'::text NOT NULL
);

CREATE TABLE vm.disks (
    tenant_id uuid NOT NULL,
    vm_id uuid NOT NULL,
    disk_id uuid NOT NULL,
    volume_name text NOT NULL,
    serial text NOT NULL,
    record jsonb NOT NULL
);

CREATE TABLE vm.guest_initializations (
    tenant_id uuid NOT NULL,
    vm_id uuid NOT NULL,
    credential_ciphertext bytea NOT NULL,
    credential_fingerprint bytea NOT NULL
);

CREATE TABLE vm.observation_work (
    tenant_id uuid NOT NULL,
    vm_id uuid NOT NULL,
    notification_generation bigint DEFAULT 1 NOT NULL,
    next_attempt_at timestamptz DEFAULT now() NOT NULL,
    not_before timestamptz DEFAULT now() NOT NULL,
    failures integer DEFAULT 0 NOT NULL,
    lease_token uuid,
    lease_until timestamptz,
    CONSTRAINT observation_work_failures_check CHECK ((failures >= 0)),
    CONSTRAINT observation_work_notification_generation_check CHECK ((notification_generation > 0))
);

CREATE TABLE vm.operations (
    tenant_id uuid NOT NULL,
    id uuid NOT NULL,
    vm_id uuid NOT NULL,
    action text NOT NULL,
    idempotency_key text NOT NULL,
    request_digest text NOT NULL,
    intent jsonb NOT NULL,
    intent_version bigint NOT NULL,
    state text NOT NULL,
    record jsonb NOT NULL,
    lease_token uuid,
    lease_until timestamptz,
    next_attempt_at timestamptz DEFAULT now() NOT NULL,
    created_at timestamptz DEFAULT now() NOT NULL,
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT operations_intent_version_check CHECK ((intent_version > 0)),
    CONSTRAINT operations_state_check CHECK ((state = ANY (ARRAY['accepted'::text, 'running'::text, 'succeeded'::text, 'failed'::text, 'unknown'::text])))
);

CREATE TABLE vm.snapshots (
    tenant_id uuid NOT NULL,
    vm_id uuid NOT NULL,
    snapshot_id uuid NOT NULL,
    record jsonb NOT NULL
);

CREATE TABLE vm.virtual_machines (
    tenant_id uuid NOT NULL,
    id uuid NOT NULL,
    create_operation_id uuid NOT NULL,
    request_digest text NOT NULL,
    spec_digest text NOT NULL,
    initial_spec jsonb NOT NULL,
    current_configuration jsonb NOT NULL,
    version bigint NOT NULL,
    closing boolean DEFAULT false NOT NULL,
    created_at timestamptz DEFAULT now() NOT NULL,
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT virtual_machines_version_check CHECK ((version > 0))
);

ALTER TABLE compute.presets
    ADD CONSTRAINT presets_check CHECK ((((compute_type = 'cpu'::text) AND (gpu IS NULL)) OR ((compute_type = 'gpu'::text) AND (gpu IS NOT NULL) AND (jsonb_typeof(gpu) = 'object'::text) AND (jsonb_strip_nulls(gpu) ?& ARRAY['profile_id'::text, 'profile_version'::text, 'spec_digest'::text, 'devices_per_instance'::text, 'cluster_id'::text, 'pool_id'::text, 'mode'::text, 'model_key'::text, 'memory_mib_per_device'::text, 'core_limit_percent'::text]) AND (NOT (gpu ? 'shared_memory_mib_per_device'::text)) AND ((((gpu ->> 'profile_version'::text))::numeric >= (1)::numeric) AND (((gpu ->> 'profile_version'::text))::numeric <= '18446744073709551615'::numeric)) AND (((gpu ->> 'profile_id'::text))::uuid IS NOT NULL) AND (((gpu ->> 'cluster_id'::text))::uuid IS NOT NULL) AND (((gpu ->> 'pool_id'::text))::uuid IS NOT NULL) AND ((gpu ->> 'spec_digest'::text) ~ '^[0-9a-f]{64}$'::text) AND (length(btrim((gpu ->> 'model_key'::text))) > 0) AND
CASE
    WHEN ((jsonb_typeof((gpu -> 'devices_per_instance'::text)) = 'number'::text) AND ((gpu ->> 'devices_per_instance'::text) ~ '^[1-9][0-9]*$'::text)) THEN ((((gpu ->> 'devices_per_instance'::text))::numeric >= (1)::numeric) AND (((gpu ->> 'devices_per_instance'::text))::numeric <= ('4294967295'::bigint)::numeric))
    ELSE false
END AND (((gpu ->> 'memory_mib_per_device'::text))::bigint > 0) AND ((((gpu ->> 'mode'::text) = 'WHOLE_EXCLUSIVE'::text) AND (((gpu ->> 'core_limit_percent'::text))::integer = 100)) OR (((gpu ->> 'mode'::text) = 'SHARED_FIXED'::text) AND ((gpu ->> 'devices_per_instance'::text) = '1'::text) AND ((((gpu ->> 'core_limit_percent'::text))::integer >= 1) AND (((gpu ->> 'core_limit_percent'::text))::integer <= 99))))))) NOT VALID;

ALTER TABLE ONLY compute.presets
    ADD CONSTRAINT presets_code_key UNIQUE (code);

ALTER TABLE ONLY compute.presets
    ADD CONSTRAINT presets_pkey PRIMARY KEY (id);

ALTER TABLE ONLY instance.borrowed_pvc_guards
    ADD CONSTRAINT borrowed_pvc_guards_pkey PRIMARY KEY (cluster_id, namespace, pvc_name);

ALTER TABLE ONLY instance.borrowed_volume_references
    ADD CONSTRAINT borrowed_volume_references_pkey PRIMARY KEY (tenant_id, instance_id, mount_path);

ALTER TABLE ONLY instance.gpu_cutover_audit
    ADD CONSTRAINT gpu_cutover_audit_pkey PRIMARY KEY (tenant_id, instance_id);

ALTER TABLE ONLY instance.instance_operations
    ADD CONSTRAINT instance_operations_pkey PRIMARY KEY (tenant_id, operation_id);

ALTER TABLE ONLY instance.instance_operations
    ADD CONSTRAINT instance_operations_tenant_id_instance_id_action_idempotenc_key UNIQUE (tenant_id, instance_id, action, idempotency_key);

ALTER TABLE ONLY instance.instance_quota_release_outbox
    ADD CONSTRAINT instance_quota_release_outbox_pkey PRIMARY KEY (tenant_id, instance_id);

ALTER TABLE ONLY instance.instance_quota_release_outbox
    ADD CONSTRAINT instance_quota_release_outbox_tenant_id_event_id_key UNIQUE (tenant_id, event_id);

ALTER TABLE ONLY instance.instance_work
    ADD CONSTRAINT instance_work_pkey PRIMARY KEY (tenant_id, instance_id);

ALTER TABLE ONLY instance.instances
    ADD CONSTRAINT instances_pkey PRIMARY KEY (tenant_id, instance_id);

ALTER TABLE ONLY instance.instances
    ADD CONSTRAINT instances_tenant_id_create_operation_id_key UNIQUE (tenant_id, create_operation_id);

ALTER TABLE ONLY instance.network_submissions
    ADD CONSTRAINT network_submissions_pkey PRIMARY KEY (tenant_id, instance_id);

ALTER TABLE ONLY instance.network_submissions
    ADD CONSTRAINT network_submissions_tenant_id_submission_id_key UNIQUE (tenant_id, submission_id);

ALTER TABLE ONLY instance.workspace_bindings
    ADD CONSTRAINT workspace_bindings_pkey PRIMARY KEY (tenant_id, instance_id);

ALTER TABLE ONLY instance.workspace_bindings
    ADD CONSTRAINT workspace_bindings_tenant_id_namespace_pvc_name_key UNIQUE (tenant_id, namespace, pvc_name);

ALTER TABLE ONLY vm.disks
    ADD CONSTRAINT disks_pkey PRIMARY KEY (tenant_id, vm_id, disk_id);

ALTER TABLE ONLY vm.disks
    ADD CONSTRAINT disks_tenant_id_vm_id_volume_name_key UNIQUE (tenant_id, vm_id, volume_name);

ALTER TABLE ONLY vm.guest_initializations
    ADD CONSTRAINT guest_initializations_pkey PRIMARY KEY (tenant_id, vm_id);

ALTER TABLE ONLY vm.observation_work
    ADD CONSTRAINT observation_work_pkey PRIMARY KEY (tenant_id, vm_id);

ALTER TABLE ONLY vm.operations
    ADD CONSTRAINT operations_pkey PRIMARY KEY (tenant_id, id);

ALTER TABLE ONLY vm.operations
    ADD CONSTRAINT operations_tenant_id_vm_id_action_idempotency_key_key UNIQUE (tenant_id, vm_id, action, idempotency_key);

ALTER TABLE ONLY vm.snapshots
    ADD CONSTRAINT snapshots_pkey PRIMARY KEY (tenant_id, vm_id, snapshot_id);

ALTER TABLE ONLY vm.virtual_machines
    ADD CONSTRAINT virtual_machines_pkey PRIMARY KEY (tenant_id, id);

ALTER TABLE ONLY vm.virtual_machines
    ADD CONSTRAINT virtual_machines_tenant_id_create_operation_id_key UNIQUE (tenant_id, create_operation_id);

CREATE INDEX presets_listing ON compute.presets USING btree (created_at DESC, id DESC);

CREATE INDEX borrowed_pvc_guards_recovery ON instance.borrowed_pvc_guards USING btree (retry_at, lease_until) WHERE (phase = ANY (ARRAY['reserved'::text, 'deleting'::text, 'observing'::text]));

CREATE INDEX borrowed_volume_references_protected ON instance.borrowed_volume_references USING btree (cluster_id, namespace, pvc_name) WHERE (state = ANY (ARRAY['pending'::text, 'active'::text, 'retiring'::text]));

CREATE INDEX instance_quota_release_due ON instance.instance_quota_release_outbox USING btree (next_attempt_at, event_id) WHERE ((NOT acknowledged) AND (cleanup_completed_at IS NOT NULL));

CREATE INDEX instance_work_due ON instance.instance_work USING btree (due_at, lease_until);

CREATE INDEX vm_native_observation_target ON vm.virtual_machines USING btree (((current_configuration #>> '{Native,Namespace}'::text[])), ((current_configuration #>> '{Native,Name}'::text[])));

CREATE INDEX vm_observation_due ON vm.observation_work USING btree (next_attempt_at);

CREATE INDEX vm_work ON vm.operations USING btree (next_attempt_at) WHERE (state = ANY (ARRAY['accepted'::text, 'running'::text, 'unknown'::text]));

CREATE TRIGGER vm_observation_insert AFTER INSERT ON vm.virtual_machines FOR EACH ROW EXECUTE FUNCTION vm.schedule_observation();

CREATE TRIGGER vm_observation_intent AFTER UPDATE OF version, closing, current_configuration ON vm.virtual_machines FOR EACH ROW EXECUTE FUNCTION vm.schedule_observation();

ALTER TABLE ONLY instance.borrowed_volume_references
    ADD CONSTRAINT borrowed_volume_reference_operation_fk FOREIGN KEY (tenant_id, operation_id) REFERENCES instance.instance_operations(tenant_id, operation_id);

ALTER TABLE ONLY instance.borrowed_volume_references
    ADD CONSTRAINT borrowed_volume_references_tenant_id_instance_id_fkey FOREIGN KEY (tenant_id, instance_id) REFERENCES instance.instances(tenant_id, instance_id);

ALTER TABLE ONLY instance.gpu_cutover_audit
    ADD CONSTRAINT gpu_cutover_audit_tenant_id_instance_id_fkey FOREIGN KEY (tenant_id, instance_id) REFERENCES instance.instances(tenant_id, instance_id);

ALTER TABLE ONLY instance.instance_operations
    ADD CONSTRAINT instance_operations_tenant_id_instance_id_fkey FOREIGN KEY (tenant_id, instance_id) REFERENCES instance.instances(tenant_id, instance_id);

ALTER TABLE ONLY instance.instance_quota_release_outbox
    ADD CONSTRAINT instance_quota_release_outbox_tenant_id_instance_id_fkey FOREIGN KEY (tenant_id, instance_id) REFERENCES instance.instances(tenant_id, instance_id);

ALTER TABLE ONLY instance.instance_work
    ADD CONSTRAINT instance_work_tenant_id_instance_id_fkey FOREIGN KEY (tenant_id, instance_id) REFERENCES instance.instances(tenant_id, instance_id);

ALTER TABLE ONLY instance.network_submissions
    ADD CONSTRAINT network_submissions_tenant_id_instance_id_fkey FOREIGN KEY (tenant_id, instance_id) REFERENCES instance.instances(tenant_id, instance_id);

ALTER TABLE ONLY instance.workspace_bindings
    ADD CONSTRAINT workspace_bindings_tenant_id_instance_id_fkey FOREIGN KEY (tenant_id, instance_id) REFERENCES instance.instances(tenant_id, instance_id);

ALTER TABLE ONLY vm.disks
    ADD CONSTRAINT disks_tenant_id_vm_id_fkey FOREIGN KEY (tenant_id, vm_id) REFERENCES vm.virtual_machines(tenant_id, id);

ALTER TABLE ONLY vm.guest_initializations
    ADD CONSTRAINT guest_initializations_tenant_id_vm_id_fkey FOREIGN KEY (tenant_id, vm_id) REFERENCES vm.virtual_machines(tenant_id, id);

ALTER TABLE ONLY vm.observation_work
    ADD CONSTRAINT observation_work_tenant_id_vm_id_fkey FOREIGN KEY (tenant_id, vm_id) REFERENCES vm.virtual_machines(tenant_id, id);

ALTER TABLE ONLY vm.operations
    ADD CONSTRAINT operations_tenant_id_vm_id_fkey FOREIGN KEY (tenant_id, vm_id) REFERENCES vm.virtual_machines(tenant_id, id);

ALTER TABLE ONLY vm.snapshots
    ADD CONSTRAINT snapshots_tenant_id_vm_id_fkey FOREIGN KEY (tenant_id, vm_id) REFERENCES vm.virtual_machines(tenant_id, id);
