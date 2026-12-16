-- Res network schema at v1.6.0 (c88cc8b86b09b4dbff4a7fce3aa7027e9fa888c8).

CREATE FUNCTION public.network_lb_retirement_is_immutable() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
 BEGIN RAISE EXCEPTION 'completed LB retirement facts are immutable'; END $$;

CREATE TABLE public.network_attachment_consumer_snapshots (
    tenant_id uuid NOT NULL,
    attachment_id text NOT NULL,
    snapshot_revision bigint DEFAULT 0 NOT NULL,
    snapshot jsonb,
    confirmed_snapshot_revision bigint DEFAULT 0 NOT NULL,
    confirmed_pod_uid text DEFAULT ''::text NOT NULL,
    CONSTRAINT network_attachment_consumer_s_confirmed_snapshot_revision_check CHECK ((confirmed_snapshot_revision >= 0)),
    CONSTRAINT network_attachment_consumer_snapshots_snapshot_check CHECK (((snapshot IS NULL) OR (jsonb_typeof(snapshot) = 'object'::text))),
    CONSTRAINT network_attachment_consumer_snapshots_snapshot_revision_check CHECK ((snapshot_revision >= 0))
);

CREATE TABLE public.network_attachment_history (
    tenant_id uuid NOT NULL,
    history_id uuid NOT NULL,
    attachment_id text NOT NULL,
    version bigint NOT NULL,
    event text NOT NULL,
    state text NOT NULL,
    reason text NOT NULL,
    pod_uid text DEFAULT ''::text NOT NULL,
    finalization_id uuid,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    CONSTRAINT network_attachment_history_state_check CHECK ((state = ANY (ARRAY['reserved'::text, 'attached'::text, 'releasing'::text, 'released'::text]))),
    CONSTRAINT network_attachment_history_version_check CHECK ((version > 0))
);

CREATE TABLE public.network_attachments (
    tenant_id uuid NOT NULL,
    attachment_id text NOT NULL,
    vpc_id text,
    subnet_id text,
    binding_id uuid NOT NULL,
    instance_id text NOT NULL,
    slot text NOT NULL,
    request_key text NOT NULL,
    submission_id uuid NOT NULL,
    generation bigint NOT NULL,
    fingerprint text NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    binding_revision text NOT NULL,
    plan jsonb NOT NULL,
    state text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    pod_name text DEFAULT ''::text NOT NULL,
    pod_uid text DEFAULT ''::text NOT NULL,
    confirm_uid text DEFAULT ''::text NOT NULL,
    finalization_id uuid,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    updated_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    observed_at timestamptz,
    released_at timestamptz,
    next_check_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    lease_owner uuid,
    lease_until timestamptz,
    epoch bigint DEFAULT 0 NOT NULL,
    requested_generation bigint DEFAULT 1 NOT NULL,
    processed_generation bigint DEFAULT 0 NOT NULL,
    retry_not_before timestamptz DEFAULT '1970-01-01 00:00:00+00'::timestamp with time zone NOT NULL,
    consumer_type text DEFAULT ''::text NOT NULL,
    observation_error text DEFAULT ''::text NOT NULL,
    current_vnic_name text DEFAULT ''::text NOT NULL,
    current_vnic_uid text DEFAULT ''::text NOT NULL,
    current_mac_address text DEFAULT ''::text NOT NULL,
    current_ips text[] DEFAULT '{}'::text[] NOT NULL,
    platform_vpc_id text,
    platform_subnet_id text,
    CONSTRAINT attachment_notification_order CHECK (((processed_generation >= 0) AND (requested_generation >= processed_generation))),
    CONSTRAINT network_attachments_attachment_id_check CHECK ((attachment_id ~ '^att_[0-9a-f]{32}$'::text)),
    CONSTRAINT network_attachments_binding_revision_check CHECK ((length(binding_revision) > 0)),
    CONSTRAINT network_attachments_check CHECK (((pod_name = ''::text) = (pod_uid = ''::text))),
    CONSTRAINT network_attachments_check1 CHECK (((confirm_uid = ''::text) OR (confirm_uid = pod_uid))),
    CONSTRAINT network_attachments_check2 CHECK (((lease_owner IS NULL) = (lease_until IS NULL))),
    CONSTRAINT network_attachments_check3 CHECK (((state = ANY (ARRAY['releasing'::text, 'released'::text])) = (finalization_id IS NOT NULL))),
    CONSTRAINT network_attachments_check4 CHECK (((state = 'released'::text) = (released_at IS NOT NULL))),
    CONSTRAINT network_attachments_cluster_id_check CHECK ((length(cluster_id) > 0)),
    CONSTRAINT network_attachments_consumer_type_check CHECK ((consumer_type = ANY (ARRAY[''::text, 'container_instance'::text, 'virtual_machine'::text, 'sandbox'::text]))),
    CONSTRAINT network_attachments_epoch_check CHECK ((epoch >= 0)),
    CONSTRAINT network_attachments_finalization_id_check CHECK ((finalization_id <> '00000000-0000-0000-0000-000000000000'::uuid)),
    CONSTRAINT network_attachments_fingerprint_check CHECK ((length(fingerprint) = 64)),
    CONSTRAINT network_attachments_generation_check CHECK ((generation > 0)),
    CONSTRAINT network_attachments_instance_id_check CHECK ((instance_id ~ '^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}$'::text)),
    CONSTRAINT network_attachments_namespace_check CHECK ((length(namespace) > 0)),
    CONSTRAINT network_attachments_network_scope CHECK ((((vpc_id IS NOT NULL) AND (subnet_id IS NOT NULL) AND (platform_vpc_id IS NULL) AND (platform_subnet_id IS NULL)) OR ((vpc_id IS NULL) AND (subnet_id IS NULL) AND (platform_vpc_id IS NOT NULL) AND (platform_subnet_id IS NOT NULL)))),
    CONSTRAINT network_attachments_plan_check CHECK ((jsonb_typeof(plan) = 'object'::text)),
    CONSTRAINT network_attachments_request_key_check CHECK (((length(request_key) >= 1) AND (length(request_key) <= 128))),
    CONSTRAINT network_attachments_slot_check CHECK ((slot = 'primary'::text)),
    CONSTRAINT network_attachments_state_check CHECK ((state = ANY (ARRAY['reserved'::text, 'attached'::text, 'releasing'::text, 'released'::text]))),
    CONSTRAINT network_attachments_submission_id_check CHECK ((submission_id <> '00000000-0000-0000-0000-000000000000'::uuid)),
    CONSTRAINT network_attachments_tenant_id_check CHECK ((tenant_id <> '00000000-0000-0000-0000-000000000000'::uuid)),
    CONSTRAINT network_attachments_version_check CHECK ((version > 0))
);

CREATE TABLE public.network_base_backfill_candidates (
    tenant_id uuid NOT NULL,
    run_id uuid NOT NULL,
    cluster_id text NOT NULL,
    vpc_id text NOT NULL,
    accepted_vpc_version bigint NOT NULL,
    state text DEFAULT 'pending'::text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    operation_id uuid,
    namespace text,
    binding_id uuid,
    provider_name text DEFAULT ''::text NOT NULL,
    provider_uid text DEFAULT ''::text NOT NULL,
    initial_state text NOT NULL,
    initial_reason text NOT NULL,
    CONSTRAINT network_base_backfill_candidates_accepted_vpc_version_check CHECK ((accepted_vpc_version > 0)),
    CONSTRAINT network_base_backfill_candidates_check CHECK (((state <> ALL (ARRAY['pending'::text, 'accepted'::text])) OR ((namespace IS NOT NULL) AND (binding_id IS NOT NULL) AND (provider_name <> ''::text)))),
    CONSTRAINT network_base_backfill_candidates_state_check CHECK ((state = ANY (ARRAY['pending'::text, 'accepted'::text, 'excluded'::text, 'conflict'::text])))
);

CREATE TABLE public.network_base_backfill_runs (
    run_id uuid NOT NULL,
    cluster_id text NOT NULL,
    pool_id text NOT NULL,
    pool_revision bigint NOT NULL,
    scope text DEFAULT 'intranet'::text NOT NULL,
    paused boolean DEFAULT true NOT NULL,
    interval_ms bigint NOT NULL,
    next_admission_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    plan_sha256 text NOT NULL,
    reviewed_at timestamptz,
    CONSTRAINT network_base_backfill_runs_interval_ms_check CHECK (((interval_ms >= 100) AND (interval_ms <= 3600000))),
    CONSTRAINT network_base_backfill_runs_plan_sha256_check CHECK ((plan_sha256 ~ '^[0-9a-f]{64}$'::text)),
    CONSTRAINT network_base_backfill_runs_scope_check CHECK ((scope = 'intranet'::text))
);

CREATE TABLE public.network_connectivity_rollout (
    cluster_id text NOT NULL,
    new_vpcs_enabled boolean DEFAULT false NOT NULL,
    legacy_aggregation_enabled boolean DEFAULT false NOT NULL,
    updated_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    CONSTRAINT network_connectivity_rollout_cluster_id_check CHECK ((cluster_id <> ''::text))
);

CREATE TABLE public.network_default_intranet_pools (
    cluster_id text NOT NULL,
    pool_id text NOT NULL,
    scope text DEFAULT 'intranet'::text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    CONSTRAINT network_default_intranet_pools_scope_check CHECK ((scope = 'intranet'::text)),
    CONSTRAINT network_default_intranet_pools_version_check CHECK ((version > 0))
);

CREATE TABLE public.network_default_public_pools (
    cluster_id text NOT NULL,
    pool_id text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    scope text DEFAULT 'public'::text NOT NULL,
    CONSTRAINT network_default_public_pools_scope_check CHECK ((scope = 'public'::text)),
    CONSTRAINT network_default_public_pools_version_check CHECK ((version > 0))
);

CREATE TABLE public.network_default_vpc_egress_history (
    history_id uuid NOT NULL,
    resource_id text NOT NULL,
    operation_id uuid NOT NULL,
    event text NOT NULL,
    actor_ref text DEFAULT ''::text NOT NULL,
    caller_ref text DEFAULT ''::text NOT NULL,
    detail jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    CONSTRAINT network_default_vpc_egress_history_detail_check CHECK ((jsonb_typeof(detail) = 'object'::text))
);

CREATE TABLE public.network_default_vpc_egress_idempotency (
    cluster_id text NOT NULL,
    idempotency_key text NOT NULL,
    fingerprint text NOT NULL,
    resource_id text NOT NULL,
    operation_id uuid NOT NULL,
    response jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    CONSTRAINT network_default_vpc_egress_idempotency_fingerprint_check CHECK ((fingerprint ~ '^[0-9a-f]{64}$'::text)),
    CONSTRAINT network_default_vpc_egress_idempotency_idempotency_key_check CHECK (((length(idempotency_key) >= 1) AND (length(idempotency_key) <= 128))),
    CONSTRAINT network_default_vpc_egress_idempotency_response_check CHECK ((jsonb_typeof(response) = 'object'::text))
);

CREATE TABLE public.network_default_vpc_egress_operations (
    operation_id uuid NOT NULL,
    resource_id text NOT NULL,
    kind text NOT NULL,
    state text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    completed_at timestamptz,
    CONSTRAINT network_default_vpc_egress_operations_check CHECK (((state = ANY (ARRAY['succeeded'::text, 'failed'::text])) = (completed_at IS NOT NULL))),
    CONSTRAINT network_default_vpc_egress_operations_check1 CHECK (((kind <> 'delete_default_vpc_egress'::text) OR (state <> 'failed'::text))),
    CONSTRAINT network_default_vpc_egress_operations_kind_check CHECK ((kind = ANY (ARRAY['create_default_vpc_egress'::text, 'delete_default_vpc_egress'::text]))),
    CONSTRAINT network_default_vpc_egress_operations_state_check CHECK ((state = ANY (ARRAY['queued'::text, 'running'::text, 'retrying'::text, 'blocked'::text, 'succeeded'::text, 'failed'::text])))
);

CREATE TABLE public.network_default_vpc_egresses (
    resource_id text NOT NULL,
    cluster_id text NOT NULL,
    cluster_uid text NOT NULL,
    default_vpc_namespace text NOT NULL,
    default_vpc_name text NOT NULL,
    default_vpc_uid text NOT NULL,
    name text NOT NULL,
    pool_id text NOT NULL,
    pool_revision bigint NOT NULL,
    state text DEFAULT 'provisioning'::text NOT NULL,
    phase text DEFAULT 'create_eip'::text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    last_operation_id uuid NOT NULL,
    eip_provider_name text NOT NULL,
    eip_provider_uid text DEFAULT ''::text NOT NULL,
    eip_binding_id uuid NOT NULL,
    snat_provider_name text NOT NULL,
    snat_provider_uid text DEFAULT ''::text NOT NULL,
    snat_binding_id uuid NOT NULL,
    address text DEFAULT ''::text NOT NULL,
    applied_enabled boolean,
    pending_action text DEFAULT ''::text NOT NULL,
    pending_unknown boolean DEFAULT false NOT NULL,
    pending_since timestamptz,
    lease_owner uuid,
    lease_until timestamptz,
    lease_epoch bigint DEFAULT 0 NOT NULL,
    next_run_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    observed_at timestamptz,
    retired_at timestamptz,
    eip_id text NOT NULL,
    observation_error text DEFAULT ''::text NOT NULL,
    requested_generation bigint DEFAULT 1 NOT NULL,
    processed_generation bigint DEFAULT 0 NOT NULL,
    retry_not_before timestamptz DEFAULT '1970-01-01 00:00:00+00'::timestamp with time zone NOT NULL,
    CONSTRAINT default_egress_notification_order CHECK (((processed_generation >= 0) AND (requested_generation >= processed_generation))),
    CONSTRAINT network_default_egress_eip_identity CHECK ((eip_id ~ '^eip_[0-9a-f]{32}$'::text)),
    CONSTRAINT network_default_vpc_egresses_check CHECK (((pending_action = ''::text) = (pending_since IS NULL))),
    CONSTRAINT network_default_vpc_egresses_check1 CHECK (((NOT pending_unknown) OR (pending_action <> ''::text))),
    CONSTRAINT network_default_vpc_egresses_check2 CHECK (((lease_owner IS NULL) = (lease_until IS NULL))),
    CONSTRAINT network_default_vpc_egresses_check3 CHECK (((state = 'deleted'::text) = (retired_at IS NOT NULL))),
    CONSTRAINT network_default_vpc_egresses_check4 CHECK (((state <> 'deleted'::text) OR ((phase = 'deleted'::text) AND (pending_action = ''::text) AND (NOT pending_unknown)))),
    CONSTRAINT network_default_vpc_egresses_cluster_uid_check CHECK ((cluster_uid <> ''::text)),
    CONSTRAINT network_default_vpc_egresses_default_vpc_name_check CHECK ((default_vpc_name = 'kcn-cluster'::text)),
    CONSTRAINT network_default_vpc_egresses_default_vpc_namespace_check CHECK ((default_vpc_namespace = 'kcn-system'::text)),
    CONSTRAINT network_default_vpc_egresses_default_vpc_uid_check CHECK ((default_vpc_uid <> ''::text)),
    CONSTRAINT network_default_vpc_egresses_name_check CHECK (((length(name) >= 1) AND (length(name) <= 128))),
    CONSTRAINT network_default_vpc_egresses_pending_action_check CHECK ((pending_action = ANY (ARRAY[''::text, 'create_eip'::text, 'create_snat'::text, 'delete_snat'::text, 'delete_eip'::text]))),
    CONSTRAINT network_default_vpc_egresses_phase_check CHECK ((phase = ANY (ARRAY['create_eip'::text, 'create_snat'::text, 'ready'::text, 'delete_snat'::text, 'delete_eip'::text, 'deleted'::text]))),
    CONSTRAINT network_default_vpc_egresses_pool_revision_check CHECK ((pool_revision > 0)),
    CONSTRAINT network_default_vpc_egresses_resource_id_check CHECK ((resource_id ~ '^dve_[0-9a-f]{32}$'::text)),
    CONSTRAINT network_default_vpc_egresses_state_check CHECK ((state = ANY (ARRAY['provisioning'::text, 'available'::text, 'degraded'::text, 'failed'::text, 'deleting'::text, 'deleted'::text]))),
    CONSTRAINT network_default_vpc_egresses_version_check CHECK ((version > 0))
);

CREATE TABLE public.network_device_adoptions (
    resource_id text NOT NULL,
    cluster_id text NOT NULL,
    kind text DEFAULT 'device'::text NOT NULL,
    device_name text NOT NULL,
    inventory_fingerprint text NOT NULL,
    node_inventory jsonb NOT NULL,
    node_progress jsonb DEFAULT '[]'::jsonb NOT NULL,
    virtual_switch_id text,
    switch_binding_id uuid,
    registration_version bigint DEFAULT 1 NOT NULL,
    retired boolean DEFAULT false NOT NULL,
    registration_closed boolean DEFAULT false NOT NULL,
    CONSTRAINT network_device_adoptions_check CHECK (((virtual_switch_id IS NULL) = (switch_binding_id IS NULL))),
    CONSTRAINT network_device_adoptions_device_name_check CHECK ((device_name ~ '^[a-zA-Z0-9_.:-]{1,15}$'::text)),
    CONSTRAINT network_device_adoptions_inventory_fingerprint_check CHECK ((inventory_fingerprint ~ '^[0-9a-f]{64}$'::text)),
    CONSTRAINT network_device_adoptions_kind_check CHECK ((kind = 'device'::text)),
    CONSTRAINT network_device_adoptions_node_inventory_check CHECK ((jsonb_typeof(node_inventory) = 'array'::text)),
    CONSTRAINT network_device_adoptions_node_progress_check CHECK ((jsonb_typeof(node_progress) = 'array'::text)),
    CONSTRAINT network_device_adoptions_registration_version_check CHECK ((registration_version > 0))
);

CREATE TABLE public.network_egress_gateways (
    resource_id text NOT NULL,
    cluster_id text NOT NULL,
    kind text DEFAULT 'egress_gateway'::text NOT NULL,
    CONSTRAINT network_egress_gateways_kind_check CHECK ((kind = 'egress_gateway'::text))
);

CREATE TABLE public.network_eip_claims (
    tenant_id uuid NOT NULL,
    claim_id uuid DEFAULT gen_random_uuid() NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    eip_id text NOT NULL,
    target_kind text NOT NULL,
    snat_id text,
    lb_id text,
    state text DEFAULT 'reserved'::text NOT NULL,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    released_at timestamptz,
    CONSTRAINT network_eip_claims_check CHECK ((((target_kind = 'vpc_snat'::text) AND (snat_id IS NOT NULL) AND (lb_id IS NULL)) OR ((target_kind = 'load_balancer'::text) AND (lb_id IS NOT NULL) AND (snat_id IS NULL)))),
    CONSTRAINT network_eip_claims_state_check CHECK ((state = ANY (ARRAY['reserved'::text, 'bound'::text]))),
    CONSTRAINT network_eip_claims_target_kind_check CHECK ((target_kind = ANY (ARRAY['vpc_snat'::text, 'load_balancer'::text])))
);

CREATE TABLE public.network_eips (
    tenant_id uuid NOT NULL,
    eip_id text NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    pool_id text NOT NULL,
    pool_revision bigint NOT NULL,
    address text DEFAULT ''::text NOT NULL,
    state text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    observed_at timestamptz,
    last_operation_id uuid NOT NULL,
    scope text DEFAULT 'public'::text NOT NULL,
    managed_by text DEFAULT 'tenant'::text NOT NULL,
    system_owner_vpc text,
    CONSTRAINT network_eips_address_check CHECK (((address = ''::text) OR ((family((address)::inet) = 4) AND (host((address)::inet) = address)))),
    CONSTRAINT network_eips_check CHECK ((((scope = 'public'::text) AND (managed_by = 'tenant'::text) AND (system_owner_vpc IS NULL)) OR ((scope = 'intranet'::text) AND (managed_by = 'system'::text) AND (system_owner_vpc IS NOT NULL)))),
    CONSTRAINT network_eips_description_check CHECK ((char_length(description) <= 1024)),
    CONSTRAINT network_eips_eip_id_check CHECK ((eip_id ~ '^eip_[0-9a-f]{32}$'::text)),
    CONSTRAINT network_eips_managed_by_check CHECK ((managed_by = ANY (ARRAY['tenant'::text, 'system'::text]))),
    CONSTRAINT network_eips_name_check CHECK (((char_length(name) >= 1) AND (char_length(name) <= 128))),
    CONSTRAINT network_eips_scope_check CHECK ((scope = ANY (ARRAY['public'::text, 'intranet'::text]))),
    CONSTRAINT network_eips_state_check CHECK ((state = ANY (ARRAY['provisioning'::text, 'available'::text, 'degraded'::text, 'failed'::text, 'deleting'::text, 'deleted'::text]))),
    CONSTRAINT network_eips_version_check CHECK ((version > 0))
);

CREATE TABLE public.network_idempotency (
    tenant_id uuid NOT NULL,
    operation_kind text NOT NULL,
    idempotency_key text NOT NULL,
    fingerprint text NOT NULL,
    fingerprint_version integer NOT NULL,
    vpc_id text,
    operation_id uuid NOT NULL,
    response jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    subnet_id text,
    eip_id text,
    snat_id text,
    lb_id text,
    vnic_id text,
    CONSTRAINT network_idempotency_check CHECK ((((vpc_id IS NOT NULL) AND (operation_kind = 'create_vpc'::text)) OR ((subnet_id IS NOT NULL) AND (operation_kind = 'create_subnet'::text)) OR ((eip_id IS NOT NULL) AND (operation_kind = 'create_eip'::text)) OR ((snat_id IS NOT NULL) AND (operation_kind = ANY (ARRAY['bind_snat'::text, 'set_snat_enabled'::text]))) OR ((lb_id IS NOT NULL) AND (operation_kind = ANY (ARRAY['create_load_balancer'::text, 'update_load_balancer'::text]))) OR ((vnic_id IS NOT NULL) AND (operation_kind = 'create_vnic'::text)))),
    CONSTRAINT network_idempotency_fingerprint_check CHECK ((fingerprint ~ '^[0-9a-f]{64}$'::text)),
    CONSTRAINT network_idempotency_fingerprint_version_check CHECK ((fingerprint_version = 1)),
    CONSTRAINT network_idempotency_idempotency_key_check CHECK (((length(idempotency_key) >= 1) AND (length(idempotency_key) <= 128))),
    CONSTRAINT network_idempotency_one_target CHECK ((num_nonnulls(vpc_id, subnet_id, eip_id, snat_id, lb_id, vnic_id) = 1)),
    CONSTRAINT network_idempotency_response_check CHECK ((jsonb_typeof(response) = 'object'::text))
);

CREATE TABLE public.network_lb_capabilities (
    cluster_id text NOT NULL,
    ready boolean NOT NULL,
    reason text NOT NULL,
    observed_at timestamptz NOT NULL
);

CREATE TABLE public.network_lb_components (
    tenant_id uuid NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    lb_id text NOT NULL,
    component_id uuid NOT NULL,
    kind text NOT NULL,
    member_id uuid,
    provider_name text NOT NULL,
    provider_uid text DEFAULT ''::text NOT NULL,
    create_dispatched boolean DEFAULT false NOT NULL,
    pending_action text DEFAULT ''::text NOT NULL,
    pending_since timestamptz,
    target_version bigint DEFAULT 1 NOT NULL,
    applied_version bigint DEFAULT 0 NOT NULL,
    applied_config_version bigint GENERATED ALWAYS AS (NULLIF(applied_version, 0)) STORED,
    deleted_at timestamptz,
    listener_id uuid,
    CONSTRAINT network_lb_components_check CHECK (((applied_version >= 0) AND (applied_version <= target_version))),
    CONSTRAINT network_lb_components_check1 CHECK (((kind = 'backend'::text) = (member_id IS NOT NULL))),
    CONSTRAINT network_lb_components_check2 CHECK (((pending_action = ''::text) = (pending_since IS NULL))),
    CONSTRAINT network_lb_components_check3 CHECK (((kind = ANY (ARRAY['route'::text, 'tcp_route'::text, 'udp_route'::text, 'policy'::text, 'client_policy'::text, 'patch_policy'::text])) = (listener_id IS NOT NULL))),
    CONSTRAINT network_lb_components_kind_check CHECK ((kind = ANY (ARRAY['envoy_proxy'::text, 'route'::text, 'tcp_route'::text, 'udp_route'::text, 'policy'::text, 'client_policy'::text, 'patch_policy'::text, 'backend'::text]))),
    CONSTRAINT network_lb_components_pending_action_check CHECK ((pending_action = ANY (ARRAY[''::text, 'create'::text, 'update'::text, 'delete'::text]))),
    CONSTRAINT network_lb_components_provider_name_check CHECK ((provider_name <> ''::text)),
    CONSTRAINT network_lb_components_target_version_check CHECK ((target_version > 0))
);

CREATE TABLE public.network_lb_configuration_listeners (
    tenant_id uuid NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    lb_id text NOT NULL,
    config_version bigint NOT NULL,
    listener_id uuid NOT NULL,
    protocol text NOT NULL,
    port integer NOT NULL,
    interval_seconds bigint NOT NULL,
    timeout_seconds bigint NOT NULL,
    unhealthy_threshold bigint NOT NULL,
    healthy_threshold bigint NOT NULL,
    health_check_port integer NOT NULL,
    parameters jsonb DEFAULT '{}'::jsonb NOT NULL,
    health_protocol text DEFAULT 'TCP'::text NOT NULL,
    health_path text DEFAULT ''::text NOT NULL,
    health_hostname text DEFAULT ''::text NOT NULL,
    CONSTRAINT network_lb_configuration_listeners_health_check_port_check CHECK (((health_check_port >= 0) AND (health_check_port <= 65535))),
    CONSTRAINT network_lb_configuration_listeners_health_protocol_check CHECK ((health_protocol = ANY (ARRAY['TCP'::text, 'HTTP'::text]))),
    CONSTRAINT network_lb_configuration_listeners_healthy_threshold_check CHECK (((healthy_threshold >= 1) AND (healthy_threshold <= '4294967295'::bigint))),
    CONSTRAINT network_lb_configuration_listeners_interval_seconds_check CHECK (((interval_seconds >= 1) AND (interval_seconds <= '4294967295'::bigint))),
    CONSTRAINT network_lb_configuration_listeners_parameters_check CHECK ((jsonb_typeof(parameters) = 'object'::text)),
    CONSTRAINT network_lb_configuration_listeners_port_check CHECK (((port >= 1) AND (port <= 65535))),
    CONSTRAINT network_lb_configuration_listeners_protocol_check CHECK ((protocol = ANY (ARRAY['HTTP'::text, 'HTTPS'::text, 'TCP'::text, 'UDP'::text, 'SSL'::text]))),
    CONSTRAINT network_lb_configuration_listeners_timeout_seconds_check CHECK (((timeout_seconds >= 1) AND (timeout_seconds <= '4294967295'::bigint))),
    CONSTRAINT network_lb_configuration_listeners_unhealthy_threshold_check CHECK (((unhealthy_threshold >= 1) AND (unhealthy_threshold <= '4294967295'::bigint)))
);

CREATE TABLE public.network_lb_configuration_members (
    tenant_id uuid NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    lb_id text NOT NULL,
    config_version bigint NOT NULL,
    member_id uuid NOT NULL,
    weight integer NOT NULL,
    CONSTRAINT network_lb_configuration_members_weight_check CHECK (((weight >= 0) AND (weight <= 1000000)))
);

CREATE TABLE public.network_lb_configurations (
    tenant_id uuid NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    lb_id text NOT NULL,
    config_version bigint NOT NULL,
    name text NOT NULL,
    description text NOT NULL,
    interval_seconds bigint NOT NULL,
    timeout_seconds bigint NOT NULL,
    unhealthy_threshold bigint NOT NULL,
    healthy_threshold bigint NOT NULL,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    health_check_port integer DEFAULT 0 NOT NULL,
    CONSTRAINT network_lb_configurations_config_version_check CHECK ((config_version > 0)),
    CONSTRAINT network_lb_configurations_description_check CHECK ((char_length(description) <= 1024)),
    CONSTRAINT network_lb_configurations_health_check_port_check CHECK (((health_check_port >= 0) AND (health_check_port <= 65535))),
    CONSTRAINT network_lb_configurations_healthy_threshold_check CHECK (((healthy_threshold >= 1) AND (healthy_threshold <= '4294967295'::bigint))),
    CONSTRAINT network_lb_configurations_interval_seconds_check CHECK (((interval_seconds >= 1) AND (interval_seconds <= '4294967295'::bigint))),
    CONSTRAINT network_lb_configurations_name_check CHECK (((char_length(name) >= 1) AND (char_length(name) <= 128))),
    CONSTRAINT network_lb_configurations_timeout_seconds_check CHECK (((timeout_seconds >= 1) AND (timeout_seconds <= '4294967295'::bigint))),
    CONSTRAINT network_lb_configurations_unhealthy_threshold_check CHECK (((unhealthy_threshold >= 1) AND (unhealthy_threshold <= '4294967295'::bigint)))
);

CREATE TABLE public.network_lb_listener_members (
    tenant_id uuid NOT NULL,
    lb_id text NOT NULL,
    config_version bigint NOT NULL,
    listener_id uuid NOT NULL,
    member_id uuid NOT NULL,
    weight integer NOT NULL,
    CONSTRAINT network_lb_listener_members_weight_check CHECK (((weight >= 0) AND (weight <= 1000000)))
);

CREATE TABLE public.network_lb_listeners (
    tenant_id uuid NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    lb_id text NOT NULL,
    listener_id uuid NOT NULL,
    protocol text DEFAULT 'HTTP'::text NOT NULL,
    port integer NOT NULL,
    name text DEFAULT 'http'::text NOT NULL,
    CONSTRAINT network_lb_listeners_name_check CHECK ((((char_length(name) >= 1) AND (char_length(name) <= 253)) AND (name ~ '^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$'::text))),
    CONSTRAINT network_lb_listeners_port_check CHECK (((port >= 1) AND (port <= 65535))),
    CONSTRAINT network_lb_listeners_protocol_check CHECK ((protocol = 'HTTP'::text))
);

CREATE TABLE public.network_lb_members (
    tenant_id uuid NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    lb_id text NOT NULL,
    member_id uuid NOT NULL,
    vpc_id text NOT NULL,
    subnet_id text NOT NULL,
    attachment_id text NOT NULL,
    address text NOT NULL,
    port integer NOT NULL,
    pod_uid text NOT NULL,
    state text DEFAULT 'unknown'::text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    observed_at timestamptz,
    CONSTRAINT network_lb_members_address_check CHECK (((family((address)::inet) = 4) AND (host((address)::inet) = address))),
    CONSTRAINT network_lb_members_pod_uid_check CHECK ((pod_uid <> ''::text)),
    CONSTRAINT network_lb_members_port_check CHECK (((port >= 1) AND (port <= 65535))),
    CONSTRAINT network_lb_members_state_check CHECK ((state = ANY (ARRAY['unknown'::text, 'available'::text, 'unavailable'::text])))
);

CREATE TABLE public.network_lb_retired_bindings (
    tenant_id uuid NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    lb_id text NOT NULL,
    binding_id uuid NOT NULL,
    provider_name text NOT NULL,
    provider_uid text NOT NULL,
    cleanup_target_version bigint NOT NULL,
    operation_id uuid NOT NULL,
    operation_state text DEFAULT 'succeeded'::text NOT NULL,
    cleanup_completed_at timestamptz NOT NULL,
    CONSTRAINT network_lb_retired_bindings_cleanup_target_version_check CHECK ((cleanup_target_version > 0)),
    CONSTRAINT network_lb_retired_bindings_operation_state_check CHECK ((operation_state = 'succeeded'::text)),
    CONSTRAINT network_lb_retired_bindings_provider_name_check CHECK ((provider_name <> ''::text)),
    CONSTRAINT network_lb_retired_bindings_provider_uid_check CHECK ((provider_uid <> ''::text))
);

CREATE TABLE public.network_lb_subnet_refs (
    tenant_id uuid NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    lb_id text NOT NULL,
    vpc_id text NOT NULL,
    subnet_id text NOT NULL,
    released_at timestamptz
);

CREATE TABLE public.network_lb_vip_intents (
    tenant_id uuid NOT NULL,
    lb_id text NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    vpc_id text NOT NULL,
    subnet_id text NOT NULL,
    address text NOT NULL,
    released_at timestamptz,
    CONSTRAINT network_lb_vip_intents_address_check CHECK (((family((address)::inet) = 4) AND (host((address)::inet) = address)))
);

CREATE TABLE public.network_legacy_device_retirement_history (
    history_id uuid NOT NULL,
    resource_id text NOT NULL,
    operation_id uuid NOT NULL,
    event text NOT NULL,
    actor_ref text DEFAULT ''::text NOT NULL,
    caller_ref text DEFAULT ''::text NOT NULL,
    detail jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    CONSTRAINT network_legacy_device_retirement_history_detail_check CHECK ((jsonb_typeof(detail) = 'object'::text))
);

CREATE TABLE public.network_legacy_device_retirement_idempotency (
    cluster_id text NOT NULL,
    idempotency_key text NOT NULL,
    fingerprint text NOT NULL,
    resource_id text NOT NULL,
    operation_id uuid NOT NULL,
    response jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    CONSTRAINT network_legacy_device_retirement_idempote_idempotency_key_check CHECK (((length(idempotency_key) >= 1) AND (length(idempotency_key) <= 128))),
    CONSTRAINT network_legacy_device_retirement_idempotency_fingerprint_check CHECK ((fingerprint ~ '^[0-9a-f]{64}$'::text)),
    CONSTRAINT network_legacy_device_retirement_idempotency_response_check CHECK ((jsonb_typeof(response) = 'object'::text))
);

CREATE TABLE public.network_legacy_device_retirements (
    resource_id text NOT NULL,
    cluster_id text NOT NULL,
    operation_id uuid NOT NULL,
    expected_version bigint NOT NULL,
    fence_version bigint NOT NULL,
    binding_id uuid NOT NULL,
    device_name text NOT NULL,
    node_inventory jsonb NOT NULL,
    pre_managed boolean NOT NULL,
    config_uid text DEFAULT ''::text NOT NULL,
    state text DEFAULT 'closing'::text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    pending_unknown boolean NOT NULL,
    legacy_pending_action text NOT NULL,
    executor_epoch bigint NOT NULL,
    drain_after timestamptz NOT NULL,
    prepared boolean DEFAULT false NOT NULL,
    config_rv text DEFAULT ''::text NOT NULL,
    config_managed_raw text DEFAULT ''::text NOT NULL,
    desired_managed_raw text DEFAULT ''::text NOT NULL,
    marker_present boolean DEFAULT false NOT NULL,
    marker_value text DEFAULT ''::text NOT NULL,
    lease_owner uuid,
    lease_until timestamptz,
    lease_epoch bigint DEFAULT 0 NOT NULL,
    next_run_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    completed_at timestamptz,
    CONSTRAINT network_legacy_device_retirements_check CHECK ((fence_version > expected_version)),
    CONSTRAINT network_legacy_device_retirements_check1 CHECK (((state = 'retired'::text) = (completed_at IS NOT NULL))),
    CONSTRAINT network_legacy_device_retirements_check2 CHECK (((state <> 'retired'::text) OR (NOT pending_unknown))),
    CONSTRAINT network_legacy_device_retirements_check3 CHECK (((lease_owner IS NULL) = (lease_until IS NULL))),
    CONSTRAINT network_legacy_device_retirements_check4 CHECK (((NOT prepared) OR ((config_uid <> ''::text) AND (config_rv <> ''::text)))),
    CONSTRAINT network_legacy_device_retirements_expected_version_check CHECK ((expected_version > 0)),
    CONSTRAINT network_legacy_device_retirements_node_inventory_check CHECK ((jsonb_typeof(node_inventory) = 'array'::text)),
    CONSTRAINT network_legacy_device_retirements_state_check CHECK ((state = ANY (ARRAY['closing'::text, 'blocked'::text, 'retired'::text]))),
    CONSTRAINT network_legacy_device_retirements_version_check CHECK ((version > 0))
);

CREATE TABLE public.network_load_balancers (
    tenant_id uuid NOT NULL,
    lb_id text NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    vpc_id text NOT NULL,
    subnet_id text NOT NULL,
    exposure text NOT NULL,
    public_eip_id text,
    public_scope text DEFAULT 'public'::text NOT NULL,
    private_ip text,
    state text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    name text DEFAULT 'load-balancer'::text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    flavor text DEFAULT 'small'::text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    updated_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    observed_at timestamptz,
    last_operation_id uuid,
    desired_version bigint DEFAULT 1 NOT NULL,
    applied_version bigint DEFAULT 0 NOT NULL,
    configuration_state text DEFAULT 'pending'::text NOT NULL,
    accepted_config_version bigint GENERATED ALWAYS AS (
CASE
    WHEN (last_operation_id IS NOT NULL) THEN desired_version
    ELSE NULL::bigint
END) STORED,
    applied_config_version bigint GENERATED ALWAYS AS (NULLIF(applied_version, 0)) STORED,
    provider_target_version bigint,
    CONSTRAINT network_lb_applied_provider_target CHECK (((0 <= applied_version) AND (applied_version <= COALESCE(provider_target_version, (0)::bigint)) AND (COALESCE(provider_target_version, (0)::bigint) <= desired_version))),
    CONSTRAINT network_lb_provider_versions CHECK (((provider_target_version IS NULL) OR (provider_target_version > 0))),
    CONSTRAINT network_load_balancers_check CHECK ((((exposure = 'private'::text) AND (public_eip_id IS NULL) AND (private_ip IS NOT NULL)) OR ((exposure = 'public'::text) AND (public_eip_id IS NOT NULL) AND (private_ip IS NULL)) OR ((exposure = 'public_private'::text) AND (public_eip_id IS NOT NULL) AND (private_ip IS NOT NULL)))),
    CONSTRAINT network_load_balancers_check1 CHECK (((applied_version >= 0) AND (applied_version <= desired_version))),
    CONSTRAINT network_load_balancers_configuration_state_check CHECK ((configuration_state = ANY (ARRAY['pending'::text, 'applying'::text, 'configured'::text, 'degraded'::text, 'unknown'::text, 'waiting_for_backends'::text]))),
    CONSTRAINT network_load_balancers_description_check CHECK ((char_length(description) <= 1024)),
    CONSTRAINT network_load_balancers_desired_version_check CHECK ((desired_version > 0)),
    CONSTRAINT network_load_balancers_exposure_check CHECK ((exposure = ANY (ARRAY['private'::text, 'public'::text, 'public_private'::text]))),
    CONSTRAINT network_load_balancers_flavor_check CHECK ((flavor = ANY (ARRAY['small'::text, 'medium'::text, 'large'::text]))),
    CONSTRAINT network_load_balancers_lb_id_check CHECK ((lb_id ~ '^lb_[0-9a-f]{32}$'::text)),
    CONSTRAINT network_load_balancers_name_check CHECK (((char_length(name) >= 1) AND (char_length(name) <= 128))),
    CONSTRAINT network_load_balancers_private_ip_check CHECK (((private_ip IS NULL) OR ((family((private_ip)::inet) = 4) AND (host((private_ip)::inet) = private_ip)))),
    CONSTRAINT network_load_balancers_public_scope_check CHECK ((public_scope = 'public'::text)),
    CONSTRAINT network_load_balancers_state_check CHECK ((state = ANY (ARRAY['provisioning'::text, 'available'::text, 'degraded'::text, 'failed'::text, 'deleting'::text, 'deleted'::text]))),
    CONSTRAINT network_load_balancers_version_check CHECK ((version > 0))
);

CREATE TABLE public.network_operations (
    tenant_id uuid NOT NULL,
    operation_id uuid NOT NULL,
    vpc_id text,
    kind text NOT NULL,
    state text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    attempt integer DEFAULT 0 NOT NULL,
    execution_epoch bigint DEFAULT 0 NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    completed_at timestamptz,
    next_attempt_at timestamptz,
    subnet_id text,
    eip_id text,
    snat_id text,
    lb_id text,
    vnic_id text,
    CONSTRAINT network_operations_attempt_check CHECK ((attempt >= 0)),
    CONSTRAINT network_operations_check CHECK (((state = ANY (ARRAY['succeeded'::text, 'failed'::text])) = (completed_at IS NOT NULL))),
    CONSTRAINT network_operations_check1 CHECK (((kind <> 'delete_vpc'::text) OR (state <> 'failed'::text))),
    CONSTRAINT network_operations_check2 CHECK (((kind <> ALL (ARRAY['delete_vpc'::text, 'delete_subnet'::text])) OR (state <> 'failed'::text))),
    CONSTRAINT network_operations_check3 CHECK (((kind <> ALL (ARRAY['delete_eip'::text, 'delete_snat'::text])) OR (state <> 'failed'::text))),
    CONSTRAINT network_operations_check4 CHECK (((kind <> 'delete_load_balancer'::text) OR (state <> 'failed'::text))),
    CONSTRAINT network_operations_check5 CHECK (((kind <> 'delete_vnic'::text) OR (state <> 'failed'::text))),
    CONSTRAINT network_operations_execution_epoch_check CHECK ((execution_epoch >= 0)),
    CONSTRAINT network_operations_one_target CHECK ((num_nonnulls(vpc_id, subnet_id, eip_id, snat_id, lb_id, vnic_id) = 1)),
    CONSTRAINT network_operations_state_check CHECK ((state = ANY (ARRAY['queued'::text, 'running'::text, 'retrying'::text, 'blocked'::text, 'succeeded'::text, 'failed'::text]))),
    CONSTRAINT network_operations_target CHECK ((((vpc_id IS NOT NULL) AND (kind = ANY (ARRAY['create_vpc'::text, 'delete_vpc'::text, 'ensure_vpc_base_connectivity'::text]))) OR ((subnet_id IS NOT NULL) AND (kind = ANY (ARRAY['create_subnet'::text, 'delete_subnet'::text]))) OR ((eip_id IS NOT NULL) AND (kind = ANY (ARRAY['create_eip'::text, 'delete_eip'::text]))) OR ((snat_id IS NOT NULL) AND (kind = ANY (ARRAY['bind_snat'::text, 'set_snat_enabled'::text, 'delete_snat'::text]))) OR ((lb_id IS NOT NULL) AND (kind = ANY (ARRAY['create_load_balancer'::text, 'update_load_balancer'::text, 'delete_load_balancer'::text]))) OR ((vnic_id IS NOT NULL) AND (kind = ANY (ARRAY['create_vnic'::text, 'delete_vnic'::text])))))
);

CREATE TABLE public.network_platform_history (
    history_id uuid NOT NULL,
    resource_id text NOT NULL,
    operation_id uuid,
    event text NOT NULL,
    resource_state text NOT NULL,
    operation_state text DEFAULT ''::text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    actor_ref text DEFAULT ''::text NOT NULL,
    caller_ref text DEFAULT ''::text NOT NULL,
    created_at timestamptz NOT NULL
);

CREATE TABLE public.network_platform_idempotency (
    cluster_id text NOT NULL,
    operation_kind text NOT NULL,
    idempotency_key text NOT NULL,
    fingerprint text NOT NULL,
    fingerprint_version integer DEFAULT 1 NOT NULL,
    resource_id text NOT NULL,
    operation_id uuid NOT NULL,
    response jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    CONSTRAINT network_platform_idempotency_fingerprint_check CHECK ((fingerprint ~ '^[0-9a-f]{64}$'::text)),
    CONSTRAINT network_platform_idempotency_fingerprint_version_check CHECK ((fingerprint_version = ANY (ARRAY[1, 2]))),
    CONSTRAINT network_platform_idempotency_idempotency_key_check CHECK (((length(idempotency_key) >= 1) AND (length(idempotency_key) <= 128))),
    CONSTRAINT network_platform_idempotency_response_check CHECK ((jsonb_typeof(response) = 'object'::text))
);

CREATE TABLE public.network_platform_network_observations (
    resource_id text NOT NULL,
    vpc_id text,
    subnet_id text,
    next_run_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    lease_owner uuid,
    lease_until timestamptz,
    lease_epoch bigint DEFAULT 0 NOT NULL,
    requested_generation bigint DEFAULT 1 NOT NULL,
    processed_generation bigint DEFAULT 0 NOT NULL,
    retry_not_before timestamptz DEFAULT '1970-01-01 00:00:00+00'::timestamp with time zone NOT NULL,
    retry_attempt integer DEFAULT 0 NOT NULL,
    observation_error text DEFAULT ''::text NOT NULL,
    CONSTRAINT network_platform_network_observations_check CHECK ((num_nonnulls(vpc_id, subnet_id) = 1)),
    CONSTRAINT network_platform_network_observations_check1 CHECK ((resource_id = COALESCE(vpc_id, subnet_id))),
    CONSTRAINT network_platform_network_observations_check2 CHECK (((lease_owner IS NULL) = (lease_until IS NULL))),
    CONSTRAINT network_platform_network_observations_check3 CHECK (((0 <= processed_generation) AND (processed_generation <= requested_generation))),
    CONSTRAINT network_platform_network_observations_lease_epoch_check CHECK ((lease_epoch >= 0)),
    CONSTRAINT network_platform_network_observations_retry_attempt_check CHECK ((retry_attempt >= 0))
);

CREATE TABLE public.network_platform_operations (
    operation_id uuid NOT NULL,
    resource_id text NOT NULL,
    kind text NOT NULL,
    state text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    attempt integer DEFAULT 0 NOT NULL,
    execution_epoch bigint DEFAULT 0 NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    completed_at timestamptz,
    next_attempt_at timestamptz,
    CONSTRAINT network_platform_operations_attempt_check CHECK ((attempt >= 0)),
    CONSTRAINT network_platform_operations_check CHECK (((state = ANY (ARRAY['succeeded'::text, 'failed'::text])) = (completed_at IS NOT NULL))),
    CONSTRAINT network_platform_operations_check1 CHECK (((kind !~~ 'delete_%'::text) OR (state <> 'failed'::text))),
    CONSTRAINT network_platform_operations_kind_check CHECK ((kind = ANY (ARRAY['adopt_device'::text, 'create_vlan'::text, 'delete_vlan'::text, 'create_egress_gateway'::text, 'delete_egress_gateway'::text, 'create_public_pool'::text, 'delete_public_pool'::text, 'set_pool_allocation'::text, 'set_default_pool'::text, 'verify_public_pool'::text, 'create_intranet_pool'::text, 'delete_intranet_pool'::text, 'set_intranet_pool_allocation'::text, 'set_default_intranet_pool'::text, 'verify_intranet_pool'::text, 'set_intranet_pool_auto_allocation'::text]))),
    CONSTRAINT network_platform_operations_state_check CHECK ((state = ANY (ARRAY['queued'::text, 'running'::text, 'retrying'::text, 'blocked'::text, 'succeeded'::text, 'failed'::text])))
);

CREATE TABLE public.network_platform_reconciliations (
    resource_id text NOT NULL,
    next_run_at timestamptz NOT NULL,
    lease_owner uuid,
    lease_until timestamptz,
    lease_epoch bigint DEFAULT 0 NOT NULL,
    requested_generation bigint DEFAULT 1 NOT NULL,
    processed_generation bigint DEFAULT 0 NOT NULL,
    retry_not_before timestamptz DEFAULT '1970-01-01 00:00:00+00'::timestamp with time zone NOT NULL,
    observation_error text DEFAULT ''::text NOT NULL,
    CONSTRAINT network_platform_reconciliations_check CHECK (((lease_owner IS NULL) = (lease_until IS NULL))),
    CONSTRAINT network_platform_reconciliations_check1 CHECK (((processed_generation >= 0) AND (requested_generation >= processed_generation))),
    CONSTRAINT network_platform_reconciliations_lease_epoch_check CHECK ((lease_epoch >= 0))
);

CREATE TABLE public.network_platform_resources (
    resource_id text NOT NULL,
    kind text NOT NULL,
    cluster_id text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    state text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    observed_at timestamptz,
    last_operation_id uuid NOT NULL,
    provider_name text NOT NULL,
    provider_uid text DEFAULT ''::text NOT NULL,
    binding_id uuid NOT NULL,
    pending_action text DEFAULT ''::text NOT NULL,
    pending_since timestamptz,
    CONSTRAINT network_platform_resources_check CHECK (((pending_action = ''::text) = (pending_since IS NULL))),
    CONSTRAINT network_platform_resources_check1 CHECK ((((kind = 'device'::text) AND (resource_id ~~ 'device_%'::text)) OR ((kind = 'vlan'::text) AND (resource_id ~~ 'vlan_%'::text)) OR ((kind = 'egress_gateway'::text) AND (resource_id ~~ 'egw_%'::text)) OR ((kind = 'public_pool'::text) AND (resource_id ~~ 'pool_%'::text)))),
    CONSTRAINT network_platform_resources_cluster_id_check CHECK ((cluster_id <> ''::text)),
    CONSTRAINT network_platform_resources_description_check CHECK ((char_length(description) <= 1024)),
    CONSTRAINT network_platform_resources_kind_check CHECK ((kind = ANY (ARRAY['device'::text, 'vlan'::text, 'egress_gateway'::text, 'public_pool'::text]))),
    CONSTRAINT network_platform_resources_name_check CHECK (((char_length(name) >= 1) AND (char_length(name) <= 128))),
    CONSTRAINT network_platform_resources_pending_action_check CHECK ((pending_action = ANY (ARRAY[''::text, 'create'::text, 'update'::text, 'delete'::text]))),
    CONSTRAINT network_platform_resources_provider_name_check CHECK ((provider_name <> ''::text)),
    CONSTRAINT network_platform_resources_resource_id_check CHECK ((resource_id ~ '^(device|vlan|egw|pool)_[0-9a-f]{32}$'::text)),
    CONSTRAINT network_platform_resources_state_check CHECK ((state = ANY (ARRAY['provisioning'::text, 'available'::text, 'degraded'::text, 'failed'::text, 'deleting'::text, 'deleted'::text]))),
    CONSTRAINT network_platform_resources_version_check CHECK ((version > 0))
);

CREATE TABLE public.network_platform_subnets (
    subnet_id text NOT NULL,
    vpc_id text NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    provider_name text NOT NULL,
    provider_uid text NOT NULL,
    binding_id uuid NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    cidr text DEFAULT ''::text NOT NULL,
    gateway text DEFAULT ''::text NOT NULL,
    exclude_ips text[] DEFAULT '{}'::text[] NOT NULL,
    dns_servers text[] DEFAULT '{}'::text[] NOT NULL,
    enable_dhcp boolean DEFAULT false NOT NULL,
    available_ip_range text,
    used_ip_range text,
    published boolean DEFAULT false NOT NULL,
    accept_new boolean DEFAULT false NOT NULL,
    state text DEFAULT 'provisioning'::text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    updated_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    observed_at timestamptz,
    CONSTRAINT network_platform_subnets_namespace_check CHECK ((namespace <> ''::text)),
    CONSTRAINT network_platform_subnets_provider_name_check CHECK ((provider_name <> ''::text)),
    CONSTRAINT network_platform_subnets_provider_uid_check CHECK ((provider_uid <> ''::text)),
    CONSTRAINT network_platform_subnets_state_check CHECK ((state = ANY (ARRAY['provisioning'::text, 'available'::text, 'degraded'::text, 'failed'::text]))),
    CONSTRAINT network_platform_subnets_subnet_id_check CHECK ((subnet_id ~ '^subnet_[0-9a-f]{32}$'::text)),
    CONSTRAINT network_platform_subnets_version_check CHECK ((version > 0))
);

CREATE TABLE public.network_platform_vpcs (
    vpc_id text NOT NULL,
    cluster_id text NOT NULL,
    cluster_uid text NOT NULL,
    namespace text NOT NULL,
    provider_name text NOT NULL,
    provider_uid text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    cidr text DEFAULT ''::text NOT NULL,
    published boolean DEFAULT false NOT NULL,
    accept_new boolean DEFAULT false NOT NULL,
    state text DEFAULT 'provisioning'::text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    updated_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    observed_at timestamptz,
    CONSTRAINT network_platform_vpcs_cluster_uid_check CHECK ((cluster_uid <> ''::text)),
    CONSTRAINT network_platform_vpcs_namespace_check CHECK ((namespace = 'kcn-system'::text)),
    CONSTRAINT network_platform_vpcs_provider_name_check CHECK ((provider_name = 'kcn-cluster'::text)),
    CONSTRAINT network_platform_vpcs_provider_uid_check CHECK ((provider_uid <> ''::text)),
    CONSTRAINT network_platform_vpcs_state_check CHECK ((state = ANY (ARRAY['provisioning'::text, 'available'::text, 'degraded'::text, 'failed'::text]))),
    CONSTRAINT network_platform_vpcs_version_check CHECK ((version > 0)),
    CONSTRAINT network_platform_vpcs_vpc_id_check CHECK ((vpc_id ~ '^vpc_[0-9a-f]{32}$'::text))
);

CREATE TABLE public.network_provider_bindings (
    tenant_id uuid NOT NULL,
    vpc_id text,
    binding_id uuid NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    provider_name text NOT NULL,
    provider_uid text DEFAULT ''::text NOT NULL,
    pending_action text DEFAULT ''::text NOT NULL,
    pending_since timestamptz,
    subnet_id text,
    resource_kind text DEFAULT 'vpc'::text NOT NULL,
    eip_id text,
    snat_id text,
    create_dispatched boolean DEFAULT true NOT NULL,
    lb_id text,
    vnic_id text,
    CONSTRAINT network_provider_bindings_check CHECK (((pending_action = ''::text) = (pending_since IS NULL))),
    CONSTRAINT network_provider_bindings_check1 CHECK ((((vpc_id IS NOT NULL) AND (resource_kind = 'vpc'::text)) OR ((subnet_id IS NOT NULL) AND (resource_kind = 'subnet'::text)) OR ((eip_id IS NOT NULL) AND (resource_kind = 'eip'::text)) OR ((snat_id IS NOT NULL) AND (resource_kind = 'snat'::text)) OR ((lb_id IS NOT NULL) AND (resource_kind = 'load_balancer'::text)) OR ((vnic_id IS NOT NULL) AND (resource_kind = 'vnic'::text)))),
    CONSTRAINT network_provider_bindings_cluster_id_check CHECK ((cluster_id <> ''::text)),
    CONSTRAINT network_provider_bindings_namespace_check CHECK ((namespace <> ''::text)),
    CONSTRAINT network_provider_bindings_one_target CHECK ((num_nonnulls(vpc_id, subnet_id, eip_id, snat_id, lb_id, vnic_id) = 1)),
    CONSTRAINT network_provider_bindings_pending_action_check CHECK ((pending_action = ANY (ARRAY[''::text, 'create'::text, 'update'::text, 'delete'::text]))),
    CONSTRAINT network_provider_bindings_provider_name_check CHECK ((provider_name <> ''::text))
);

CREATE TABLE public.network_public_pools (
    resource_id text NOT NULL,
    cluster_id text NOT NULL,
    kind text DEFAULT 'public_pool'::text NOT NULL,
    mode text NOT NULL,
    gateway_id text,
    cidr text NOT NULL,
    ovn_gateway_ip text NOT NULL,
    excluded_ips text[] NOT NULL,
    vlan_network_id text,
    upstream_gateway_ip text,
    allocation_enabled boolean DEFAULT false NOT NULL,
    config_revision bigint DEFAULT 1 NOT NULL,
    verification jsonb,
    verification_expires_at timestamptz,
    retired boolean DEFAULT false NOT NULL,
    scope text DEFAULT 'public'::text NOT NULL,
    default_vpc_name text DEFAULT ''::text NOT NULL,
    default_vpc_uid text DEFAULT ''::text NOT NULL,
    intranet_networks text[] DEFAULT '{}'::text[] NOT NULL,
    managed_gateway boolean DEFAULT false NOT NULL,
    CONSTRAINT network_managed_gateway_public CHECK (((NOT managed_gateway) OR ((scope = 'public'::text) AND (gateway_id IS NOT NULL)))),
    CONSTRAINT network_pool_scope_config CHECK ((((scope = 'public'::text) AND (gateway_id IS NOT NULL) AND (default_vpc_name = ''::text) AND (default_vpc_uid = ''::text) AND (cardinality(intranet_networks) = 0)) OR ((scope = 'intranet'::text) AND (gateway_id IS NULL) AND (mode = 'overlay'::text) AND (default_vpc_name <> ''::text) AND (default_vpc_uid <> ''::text)))),
    CONSTRAINT network_public_pools_check CHECK (((family((ovn_gateway_ip)::inet) = 4) AND (host((ovn_gateway_ip)::inet) = ovn_gateway_ip) AND ((ovn_gateway_ip)::inet << ((cidr)::cidr)::inet) AND ((ovn_gateway_ip)::inet <> (network((cidr)::inet))::inet) AND ((ovn_gateway_ip)::inet <> broadcast((cidr)::inet)))),
    CONSTRAINT network_public_pools_check1 CHECK ((((mode = 'overlay'::text) AND (vlan_network_id IS NULL) AND (upstream_gateway_ip IS NULL)) OR ((mode = 'underlay'::text) AND (vlan_network_id IS NOT NULL) AND (upstream_gateway_ip IS NOT NULL) AND (family((upstream_gateway_ip)::inet) = 4) AND (host((upstream_gateway_ip)::inet) = upstream_gateway_ip) AND ((upstream_gateway_ip)::inet << ((cidr)::cidr)::inet) AND ((upstream_gateway_ip)::inet <> (network((cidr)::inet))::inet) AND ((upstream_gateway_ip)::inet <> broadcast((cidr)::inet)) AND (upstream_gateway_ip <> ovn_gateway_ip)))),
    CONSTRAINT network_public_pools_check2 CHECK (((verification IS NULL) = (verification_expires_at IS NULL))),
    CONSTRAINT network_public_pools_cidr_check CHECK (((family((cidr)::inet) = 4) AND (masklen((cidr)::inet) <= 30) AND (((cidr)::cidr)::text = cidr))),
    CONSTRAINT network_public_pools_config_revision_check CHECK ((config_revision > 0)),
    CONSTRAINT network_public_pools_kind_check CHECK ((kind = 'public_pool'::text)),
    CONSTRAINT network_public_pools_mode_check CHECK ((mode = ANY (ARRAY['overlay'::text, 'underlay'::text]))),
    CONSTRAINT network_public_pools_scope_check CHECK ((scope = ANY (ARRAY['public'::text, 'intranet'::text])))
);

CREATE TABLE public.network_reconciliations (
    tenant_id uuid NOT NULL,
    vpc_id text,
    next_run_at timestamptz NOT NULL,
    lease_owner uuid,
    lease_until timestamptz,
    lease_epoch bigint DEFAULT 0 NOT NULL,
    subnet_id text,
    reconciliation_id uuid DEFAULT gen_random_uuid() NOT NULL,
    requested_generation bigint DEFAULT 1 NOT NULL,
    processed_generation bigint DEFAULT 0 NOT NULL,
    retry_not_before timestamptz DEFAULT '1970-01-01 00:00:00+00'::timestamp with time zone NOT NULL,
    eip_id text,
    snat_id text,
    retired boolean DEFAULT false NOT NULL,
    lb_id text,
    vnic_id text,
    observation_error text DEFAULT ''::text NOT NULL,
    CONSTRAINT network_reconciliations_check CHECK (((lease_owner IS NULL) = (lease_until IS NULL))),
    CONSTRAINT network_reconciliations_lease_epoch_check CHECK ((lease_epoch >= 0)),
    CONSTRAINT network_reconciliations_one_target CHECK ((num_nonnulls(vpc_id, subnet_id, eip_id, snat_id, lb_id, vnic_id) = 1)),
    CONSTRAINT reconciliation_notification_order CHECK (((processed_generation >= 0) AND (requested_generation >= processed_generation)))
);

CREATE TABLE public.network_resource_history (
    tenant_id uuid NOT NULL,
    history_id uuid NOT NULL,
    vpc_id text,
    operation_id uuid,
    event text NOT NULL,
    resource_state text NOT NULL,
    operation_state text DEFAULT ''::text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    actor_ref text DEFAULT ''::text NOT NULL,
    caller_ref text DEFAULT ''::text NOT NULL,
    correlation_id text DEFAULT ''::text NOT NULL,
    identity_verified boolean DEFAULT false NOT NULL,
    created_at timestamptz NOT NULL,
    subnet_id text,
    eip_id text,
    snat_id text,
    lb_id text,
    vnic_id text,
    CONSTRAINT network_resource_history_actor_ref_check CHECK ((char_length(actor_ref) <= 256)),
    CONSTRAINT network_resource_history_caller_ref_check CHECK ((char_length(caller_ref) <= 256)),
    CONSTRAINT network_resource_history_correlation_id_check CHECK ((char_length(correlation_id) <= 256)),
    CONSTRAINT network_resource_history_identity_verified_check CHECK ((NOT identity_verified)),
    CONSTRAINT network_resource_history_one_target CHECK ((num_nonnulls(vpc_id, subnet_id, eip_id, snat_id, lb_id, vnic_id) = 1)),
    CONSTRAINT network_resource_history_resource_state_check CHECK ((resource_state = ANY (ARRAY['provisioning'::text, 'available'::text, 'degraded'::text, 'failed'::text, 'deleting'::text, 'deleted'::text])))
);

CREATE TABLE public.network_security_group_idempotency (
    tenant_id uuid NOT NULL,
    action text NOT NULL,
    idempotency_key text NOT NULL,
    fingerprint text NOT NULL,
    response jsonb NOT NULL
);

CREATE TABLE public.network_security_group_operations (
    tenant_id uuid NOT NULL,
    operation_id uuid NOT NULL,
    actor_ref text DEFAULT ''::text NOT NULL,
    caller_ref text DEFAULT ''::text NOT NULL,
    intent jsonb NOT NULL,
    payload jsonb NOT NULL,
    CONSTRAINT network_security_group_operations_payload_check CHECK ((jsonb_typeof(payload) = 'object'::text))
);

CREATE TABLE public.network_security_group_reconciliations (
    tenant_id uuid NOT NULL,
    target_type text NOT NULL,
    target_id text NOT NULL,
    requested_version bigint NOT NULL,
    next_run_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    lease_owner uuid,
    lease_until timestamptz,
    lease_epoch bigint DEFAULT 0 NOT NULL,
    observation_error text DEFAULT ''::text NOT NULL,
    requested_generation bigint DEFAULT 1 NOT NULL,
    processed_generation bigint DEFAULT 0 NOT NULL,
    retry_not_before timestamptz DEFAULT '1970-01-01 00:00:00+00'::timestamp with time zone NOT NULL,
    CONSTRAINT network_security_group_reconciliations_check CHECK (((lease_owner IS NULL) = (lease_until IS NULL))),
    CONSTRAINT network_security_group_reconciliations_target_type_check CHECK ((target_type = ANY (ARRAY['security_group'::text, 'eip'::text, 'container'::text, 'vm'::text, 'vnic'::text]))),
    CONSTRAINT security_group_notification_order CHECK (((processed_generation >= 0) AND (requested_generation >= processed_generation)))
);

CREATE TABLE public.network_security_group_references (
    tenant_id uuid NOT NULL,
    target_type text NOT NULL,
    target_id text NOT NULL,
    security_group_id text NOT NULL,
    released boolean DEFAULT false NOT NULL
);

CREATE TABLE public.network_security_group_targets (
    tenant_id uuid NOT NULL,
    target_type text NOT NULL,
    target_id text NOT NULL,
    version bigint NOT NULL,
    payload jsonb NOT NULL,
    CONSTRAINT network_security_group_targets_payload_check CHECK ((jsonb_typeof(payload) = 'object'::text)),
    CONSTRAINT network_security_group_targets_target_type_check CHECK ((target_type = ANY (ARRAY['eip'::text, 'container'::text, 'vm'::text, 'vnic'::text]))),
    CONSTRAINT network_security_group_targets_version_check CHECK ((version > 0))
);

CREATE TABLE public.network_security_groups (
    tenant_id uuid NOT NULL,
    security_group_id text NOT NULL,
    version bigint NOT NULL,
    state text NOT NULL,
    payload jsonb NOT NULL,
    CONSTRAINT network_security_groups_payload_check CHECK ((jsonb_typeof(payload) = 'object'::text)),
    CONSTRAINT network_security_groups_security_group_id_check CHECK ((security_group_id ~ '^sg_[0-9a-f]{32}$'::text)),
    CONSTRAINT network_security_groups_version_check CHECK ((version > 0))
);

CREATE TABLE public.network_snat_bindings (
    tenant_id uuid NOT NULL,
    snat_id text NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    vpc_id text NOT NULL,
    eip_id text NOT NULL,
    desired_enabled boolean NOT NULL,
    applied_enabled boolean,
    state text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    observed_at timestamptz,
    last_operation_id uuid NOT NULL,
    purpose text DEFAULT 'public'::text NOT NULL,
    system_owner_vpc text GENERATED ALWAYS AS (
CASE
    WHEN (purpose = 'intranet'::text) THEN vpc_id
    ELSE NULL::text
END) STORED,
    CONSTRAINT network_snat_bindings_description_check CHECK ((char_length(description) <= 1024)),
    CONSTRAINT network_snat_bindings_name_check CHECK (((char_length(name) >= 1) AND (char_length(name) <= 128))),
    CONSTRAINT network_snat_bindings_purpose_check CHECK ((purpose = ANY (ARRAY['public'::text, 'intranet'::text]))),
    CONSTRAINT network_snat_bindings_snat_id_check CHECK ((snat_id ~ '^snat_[0-9a-f]{32}$'::text)),
    CONSTRAINT network_snat_bindings_state_check CHECK ((state = ANY (ARRAY['provisioning'::text, 'available'::text, 'degraded'::text, 'failed'::text, 'deleting'::text, 'deleted'::text]))),
    CONSTRAINT network_snat_bindings_version_check CHECK ((version > 0))
);

CREATE TABLE public.network_subnets (
    tenant_id uuid NOT NULL,
    subnet_id text NOT NULL,
    vpc_id text NOT NULL,
    name text NOT NULL,
    description text NOT NULL,
    cidr text NOT NULL,
    gateway text NOT NULL,
    state text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    observed_at timestamptz,
    last_operation_id uuid NOT NULL,
    available_ip_count bigint,
    used_ip_count bigint,
    available_ip_range text,
    used_ip_range text,
    exclude_ips text[] DEFAULT '{}'::text[] NOT NULL,
    enable_dhcp boolean DEFAULT false NOT NULL,
    dns_servers text[] DEFAULT '{}'::text[] NOT NULL,
    CONSTRAINT network_subnets_available_ip_count_check CHECK ((available_ip_count >= 0)),
    CONSTRAINT network_subnets_check CHECK (((family((gateway)::inet) = 4) AND (masklen((gateway)::inet) = 32) AND ((gateway)::inet << ((cidr)::cidr)::inet) AND ((gateway)::inet <> (network((cidr)::inet))::inet) AND ((gateway)::inet <> broadcast((cidr)::inet)) AND (host((gateway)::inet) = gateway))),
    CONSTRAINT network_subnets_cidr_check CHECK (((family((cidr)::inet) = 4) AND (masklen((cidr)::inet) <= 30) AND (((cidr)::cidr)::text = cidr) AND ((((cidr)::cidr)::inet <<= ('10.0.0.0/8'::cidr)::inet) OR (((cidr)::cidr)::inet <<= ('172.16.0.0/12'::cidr)::inet) OR (((cidr)::cidr)::inet <<= ('192.168.0.0/16'::cidr)::inet)))),
    CONSTRAINT network_subnets_description_check CHECK ((char_length(description) <= 1024)),
    CONSTRAINT network_subnets_name_check CHECK (((char_length(name) >= 1) AND (char_length(name) <= 128))),
    CONSTRAINT network_subnets_state_check CHECK ((state = ANY (ARRAY['provisioning'::text, 'available'::text, 'degraded'::text, 'failed'::text, 'deleting'::text, 'deleted'::text]))),
    CONSTRAINT network_subnets_subnet_id_check CHECK ((subnet_id ~ '^subnet_[0-9a-f]{32}$'::text)),
    CONSTRAINT network_subnets_used_ip_count_check CHECK ((used_ip_count >= 0)),
    CONSTRAINT network_subnets_version_check CHECK ((version > 0))
);

CREATE TABLE public.network_tenant_namespaces (
    tenant_id uuid NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    namespace_uid text,
    basic_isolation_name text DEFAULT ''::text NOT NULL,
    basic_isolation_uid text DEFAULT ''::text NOT NULL,
    CONSTRAINT network_tenant_namespaces_check CHECK (((basic_isolation_uid = ''::text) OR (basic_isolation_name <> ''::text))),
    CONSTRAINT network_tenant_namespaces_cluster_id_check CHECK ((cluster_id <> ''::text)),
    CONSTRAINT network_tenant_namespaces_namespace_check CHECK ((namespace <> ''::text)),
    CONSTRAINT network_tenant_namespaces_uid_nonempty CHECK (((namespace_uid IS NULL) OR (btrim(namespace_uid) <> ''::text)))
);

CREATE TABLE public.network_virtual_switch_history (
    history_id uuid NOT NULL,
    resource_id text NOT NULL,
    operation_id uuid,
    event text NOT NULL,
    actor_ref text DEFAULT ''::text NOT NULL,
    caller_ref text DEFAULT ''::text NOT NULL,
    detail jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamptz NOT NULL
);

CREATE TABLE public.network_virtual_switch_idempotency (
    operation_kind text NOT NULL,
    idempotency_key text NOT NULL,
    fingerprint text NOT NULL,
    resource_id text NOT NULL,
    operation_id uuid NOT NULL,
    response jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    CONSTRAINT network_virtual_switch_idempotency_fingerprint_check CHECK ((fingerprint ~ '^[0-9a-f]{64}$'::text)),
    CONSTRAINT network_virtual_switch_idempotency_idempotency_key_check CHECK (((length(idempotency_key) >= 1) AND (length(idempotency_key) <= 128))),
    CONSTRAINT network_virtual_switch_idempotency_operation_kind_check CHECK ((operation_kind = 'create_virtual_switch'::text)),
    CONSTRAINT network_virtual_switch_idempotency_response_check CHECK ((jsonb_typeof(response) = 'object'::text))
);

CREATE TABLE public.network_virtual_switch_operations (
    operation_id uuid NOT NULL,
    resource_id text NOT NULL,
    kind text NOT NULL,
    state text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    completed_at timestamptz,
    CONSTRAINT network_virtual_switch_operations_check CHECK (((state = 'succeeded'::text) = (completed_at IS NOT NULL))),
    CONSTRAINT network_virtual_switch_operations_kind_check CHECK ((kind = ANY (ARRAY['create_virtual_switch'::text, 'delete_virtual_switch'::text]))),
    CONSTRAINT network_virtual_switch_operations_state_check CHECK ((state = ANY (ARRAY['queued'::text, 'running'::text, 'retrying'::text, 'blocked'::text, 'succeeded'::text])))
);

CREATE TABLE public.network_virtual_switch_reconciliations (
    resource_id text NOT NULL,
    next_run_at timestamptz NOT NULL,
    lease_owner uuid,
    lease_until timestamptz,
    lease_epoch bigint DEFAULT 0 NOT NULL,
    observation_error text DEFAULT ''::text NOT NULL,
    requested_generation bigint DEFAULT 1 NOT NULL,
    processed_generation bigint DEFAULT 0 NOT NULL,
    retry_not_before timestamptz DEFAULT '1970-01-01 00:00:00+00'::timestamp with time zone NOT NULL,
    CONSTRAINT network_virtual_switch_reconciliations_check CHECK (((lease_owner IS NULL) = (lease_until IS NULL))),
    CONSTRAINT virtual_switch_notification_order CHECK (((processed_generation >= 0) AND (requested_generation >= processed_generation)))
);

CREATE TABLE public.network_virtual_switches (
    resource_id text NOT NULL,
    name text NOT NULL,
    state text DEFAULT 'available'::text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    last_operation_id uuid NOT NULL,
    cluster_id text DEFAULT ''::text NOT NULL,
    binding_id uuid,
    binding_version bigint DEFAULT 0 NOT NULL,
    binding_state text DEFAULT 'unbound'::text NOT NULL,
    membership_fingerprint text DEFAULT ''::text NOT NULL,
    nodes jsonb DEFAULT '[]'::jsonb NOT NULL,
    CONSTRAINT network_virtual_switches_binding_state_check CHECK ((binding_state = ANY (ARRAY['unbound'::text, 'pending'::text, 'configured'::text, 'degraded'::text, 'cleaning'::text, 'cleaned'::text]))),
    CONSTRAINT network_virtual_switches_binding_version_check CHECK ((binding_version >= 0)),
    CONSTRAINT network_virtual_switches_check CHECK (((binding_id IS NULL) = (cluster_id = ''::text))),
    CONSTRAINT network_virtual_switches_check1 CHECK (((binding_id IS NULL) = (binding_version = 0))),
    CONSTRAINT network_virtual_switches_check2 CHECK (((binding_id IS NULL) OR (membership_fingerprint ~ '^[0-9a-f]{64}$'::text))),
    CONSTRAINT network_virtual_switches_name_check CHECK ((((length(name) >= 1) AND (length(name) <= 63)) AND (name ~ '^[a-zA-Z0-9]([a-zA-Z0-9_-]*[a-zA-Z0-9])?$'::text))),
    CONSTRAINT network_virtual_switches_nodes_check CHECK ((jsonb_typeof(nodes) = 'array'::text)),
    CONSTRAINT network_virtual_switches_resource_id_check CHECK ((resource_id ~ '^vsw_[0-9a-f]{32}$'::text)),
    CONSTRAINT network_virtual_switches_state_check CHECK ((state = ANY (ARRAY['available'::text, 'degraded'::text, 'deleting'::text, 'deleted'::text]))),
    CONSTRAINT network_virtual_switches_version_check CHECK ((version > 0))
);

CREATE TABLE public.network_vlan_networks (
    resource_id text NOT NULL,
    cluster_id text NOT NULL,
    kind text DEFAULT 'vlan'::text NOT NULL,
    device_id text NOT NULL,
    vlan_id integer NOT NULL,
    retired boolean DEFAULT false NOT NULL,
    virtual_switch_id text,
    CONSTRAINT network_vlan_networks_kind_check CHECK ((kind = 'vlan'::text)),
    CONSTRAINT network_vlan_networks_vlan_id_check CHECK (((vlan_id >= 0) AND (vlan_id <= 4094)))
);

CREATE TABLE public.network_vm_namespaces (
    tenant_id uuid NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    namespace_uid text NOT NULL,
    management_id uuid NOT NULL,
    template_id text NOT NULL,
    nad_name text NOT NULL,
    nad_uid text DEFAULT ''::text NOT NULL,
    nad_config text NOT NULL,
    nad_config_digest text NOT NULL,
    service_account text NOT NULL,
    service_account_uid text DEFAULT ''::text NOT NULL,
    ready boolean DEFAULT false NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    updated_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    CONSTRAINT network_vm_namespaces_check CHECK (((NOT ready) OR ((nad_uid <> ''::text) AND (service_account_uid <> ''::text) AND (reason = ''::text)))),
    CONSTRAINT network_vm_namespaces_nad_config_check CHECK ((jsonb_typeof((nad_config)::jsonb) = 'object'::text)),
    CONSTRAINT network_vm_namespaces_nad_config_digest_check CHECK ((nad_config_digest ~ '^[0-9a-f]{64}$'::text)),
    CONSTRAINT network_vm_namespaces_nad_name_check CHECK ((nad_name <> ''::text)),
    CONSTRAINT network_vm_namespaces_namespace_uid_check CHECK ((namespace_uid <> ''::text)),
    CONSTRAINT network_vm_namespaces_service_account_check CHECK ((service_account <> ''::text)),
    CONSTRAINT network_vm_namespaces_template_id_check CHECK ((template_id = 'kcn-single-plugin-v1'::text))
);

CREATE TABLE public.network_vnic_bindings (
    tenant_id uuid NOT NULL,
    binding_id uuid NOT NULL,
    vnic_id text NOT NULL,
    consumer_kind text NOT NULL,
    consumer_id text NOT NULL,
    slot text NOT NULL,
    operation_id text NOT NULL,
    requested_revision bigint NOT NULL,
    applied_revision bigint DEFAULT 0 NOT NULL,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    released_at timestamptz,
    CONSTRAINT network_vnic_bindings_consumer_kind_check CHECK ((consumer_kind = ANY (ARRAY['vm'::text, 'container'::text]))),
    CONSTRAINT network_vnic_bindings_requested_revision_check CHECK ((requested_revision > 0)),
    CONSTRAINT network_vnic_bindings_slot_check CHECK ((slot = 'primary'::text))
);

CREATE TABLE public.network_vnics (
    tenant_id uuid NOT NULL,
    vnic_id text NOT NULL,
    vpc_id text,
    subnet_id text,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    state text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    mac_address text DEFAULT ''::text NOT NULL,
    primary_ip text DEFAULT ''::text NOT NULL,
    ips text[] DEFAULT '{}'::text[] NOT NULL,
    security_group_ids text[] DEFAULT '{}'::text[] NOT NULL,
    observed_at timestamptz,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    last_operation_id uuid NOT NULL,
    requested_ip text DEFAULT ''::text NOT NULL,
    requested_mac text DEFAULT ''::text NOT NULL,
    platform_vpc_id text,
    platform_subnet_id text,
    CONSTRAINT network_vnics_description_check CHECK ((char_length(description) <= 1024)),
    CONSTRAINT network_vnics_name_check CHECK (((char_length(name) >= 1) AND (char_length(name) <= 128))),
    CONSTRAINT network_vnics_network_scope CHECK ((((vpc_id IS NOT NULL) AND (subnet_id IS NOT NULL) AND (platform_vpc_id IS NULL) AND (platform_subnet_id IS NULL)) OR ((vpc_id IS NULL) AND (subnet_id IS NULL) AND (platform_vpc_id IS NOT NULL) AND (platform_subnet_id IS NOT NULL)))),
    CONSTRAINT network_vnics_requested_mac_check CHECK (((requested_mac = ''::text) OR (requested_mac ~ '^[0-9a-f]{2}(:[0-9a-f]{2}){5}$'::text))),
    CONSTRAINT network_vnics_state_check CHECK ((state = ANY (ARRAY['provisioning'::text, 'available'::text, 'degraded'::text, 'failed'::text, 'deleting'::text, 'deleted'::text]))),
    CONSTRAINT network_vnics_version_check CHECK ((version > 0)),
    CONSTRAINT network_vnics_vnic_id_check CHECK ((vnic_id ~ '^vnic_[0-9a-f]{32}$'::text))
);

CREATE TABLE public.network_vpc_base_connectivity (
    tenant_id uuid NOT NULL,
    vpc_id text NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    pool_id text NOT NULL,
    pool_revision bigint NOT NULL,
    purpose text DEFAULT 'intranet'::text NOT NULL,
    eip_id text NOT NULL,
    snat_id text NOT NULL,
    operation_id uuid NOT NULL,
    state text DEFAULT 'pending'::text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    observed_at timestamptz,
    terminating boolean DEFAULT false NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    CONSTRAINT network_vpc_base_connectivity_purpose_check CHECK ((purpose = 'intranet'::text)),
    CONSTRAINT network_vpc_base_connectivity_state_check CHECK ((state = ANY (ARRAY['pending'::text, 'ready'::text, 'degraded'::text, 'deleting'::text, 'deleted'::text]))),
    CONSTRAINT network_vpc_base_connectivity_version_check CHECK ((version > 0))
);

CREATE TABLE public.network_vpcs (
    tenant_id uuid NOT NULL,
    vpc_id text NOT NULL,
    name text NOT NULL,
    description text NOT NULL,
    cidr text NOT NULL,
    state text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    observed_at timestamptz,
    last_operation_id uuid NOT NULL,
    base_connectivity_required boolean DEFAULT false NOT NULL,
    CONSTRAINT network_vpcs_cidr_check CHECK (((family((cidr)::inet) = 4) AND (masklen((cidr)::inet) <= 30) AND (((cidr)::cidr)::text = cidr) AND ((((cidr)::cidr)::inet <<= ('10.0.0.0/8'::cidr)::inet) OR (((cidr)::cidr)::inet <<= ('172.16.0.0/12'::cidr)::inet) OR (((cidr)::cidr)::inet <<= ('192.168.0.0/16'::cidr)::inet)))),
    CONSTRAINT network_vpcs_description_check CHECK ((char_length(description) <= 1024)),
    CONSTRAINT network_vpcs_name_check CHECK (((char_length(name) >= 1) AND (char_length(name) <= 128))),
    CONSTRAINT network_vpcs_state_check CHECK ((state = ANY (ARRAY['provisioning'::text, 'available'::text, 'degraded'::text, 'failed'::text, 'deleting'::text, 'deleted'::text]))),
    CONSTRAINT network_vpcs_version_check CHECK ((version > 0)),
    CONSTRAINT network_vpcs_vpc_id_check CHECK ((vpc_id ~ '^vpc_[0-9a-f]{32}$'::text))
);

ALTER TABLE ONLY public.network_attachment_consumer_snapshots
    ADD CONSTRAINT network_attachment_consumer_snapshots_pkey PRIMARY KEY (tenant_id, attachment_id);

ALTER TABLE ONLY public.network_attachment_history
    ADD CONSTRAINT network_attachment_history_pkey PRIMARY KEY (tenant_id, history_id);

ALTER TABLE ONLY public.network_attachments
    ADD CONSTRAINT network_attachments_pkey PRIMARY KEY (tenant_id, attachment_id);

ALTER TABLE ONLY public.network_attachments
    ADD CONSTRAINT network_attachments_tenant_id_cluster_id_namespace_vpc_id_s_key UNIQUE (tenant_id, cluster_id, namespace, vpc_id, subnet_id, attachment_id);

ALTER TABLE ONLY public.network_attachments
    ADD CONSTRAINT network_attachments_tenant_id_instance_id_slot_request_key_key UNIQUE (tenant_id, instance_id, slot, request_key);

ALTER TABLE ONLY public.network_base_backfill_candidates
    ADD CONSTRAINT network_base_backfill_candidates_pkey PRIMARY KEY (tenant_id, run_id, vpc_id);

ALTER TABLE ONLY public.network_base_backfill_runs
    ADD CONSTRAINT network_base_backfill_runs_pkey PRIMARY KEY (run_id);

ALTER TABLE ONLY public.network_base_backfill_runs
    ADD CONSTRAINT network_base_backfill_runs_run_id_cluster_id_key UNIQUE (run_id, cluster_id);

ALTER TABLE ONLY public.network_connectivity_rollout
    ADD CONSTRAINT network_connectivity_rollout_pkey PRIMARY KEY (cluster_id);

ALTER TABLE ONLY public.network_default_vpc_egresses
    ADD CONSTRAINT network_default_egress_eip_unique UNIQUE (eip_id);

ALTER TABLE ONLY public.network_default_intranet_pools
    ADD CONSTRAINT network_default_intranet_pools_pkey PRIMARY KEY (cluster_id);

ALTER TABLE ONLY public.network_default_public_pools
    ADD CONSTRAINT network_default_public_pools_pkey PRIMARY KEY (cluster_id);

ALTER TABLE ONLY public.network_default_vpc_egress_history
    ADD CONSTRAINT network_default_vpc_egress_history_pkey PRIMARY KEY (history_id);

ALTER TABLE ONLY public.network_default_vpc_egress_idempotency
    ADD CONSTRAINT network_default_vpc_egress_idempotency_pkey PRIMARY KEY (cluster_id, idempotency_key);

ALTER TABLE ONLY public.network_default_vpc_egress_operations
    ADD CONSTRAINT network_default_vpc_egress_operati_resource_id_operation_id_key UNIQUE (resource_id, operation_id);

ALTER TABLE ONLY public.network_default_vpc_egress_operations
    ADD CONSTRAINT network_default_vpc_egress_operations_pkey PRIMARY KEY (operation_id);

ALTER TABLE ONLY public.network_default_vpc_egresses
    ADD CONSTRAINT network_default_vpc_egresses_cluster_id_default_vpc_namesp_key1 UNIQUE (cluster_id, default_vpc_namespace, snat_provider_name);

ALTER TABLE ONLY public.network_default_vpc_egresses
    ADD CONSTRAINT network_default_vpc_egresses_cluster_id_default_vpc_namespa_key UNIQUE (cluster_id, default_vpc_namespace, eip_provider_name);

ALTER TABLE ONLY public.network_default_vpc_egresses
    ADD CONSTRAINT network_default_vpc_egresses_cluster_id_resource_id_key UNIQUE (cluster_id, resource_id);

ALTER TABLE ONLY public.network_default_vpc_egresses
    ADD CONSTRAINT network_default_vpc_egresses_eip_binding_id_key UNIQUE (eip_binding_id);

ALTER TABLE ONLY public.network_default_vpc_egresses
    ADD CONSTRAINT network_default_vpc_egresses_pkey PRIMARY KEY (resource_id);

ALTER TABLE ONLY public.network_default_vpc_egresses
    ADD CONSTRAINT network_default_vpc_egresses_snat_binding_id_key UNIQUE (snat_binding_id);

ALTER TABLE ONLY public.network_device_adoptions
    ADD CONSTRAINT network_device_adoptions_cluster_id_resource_id_key UNIQUE (cluster_id, resource_id);

ALTER TABLE ONLY public.network_device_adoptions
    ADD CONSTRAINT network_device_adoptions_pkey PRIMARY KEY (resource_id);

ALTER TABLE ONLY public.network_egress_gateways
    ADD CONSTRAINT network_egress_gateways_cluster_id_resource_id_key UNIQUE (cluster_id, resource_id);

ALTER TABLE ONLY public.network_egress_gateways
    ADD CONSTRAINT network_egress_gateways_pkey PRIMARY KEY (resource_id);

ALTER TABLE ONLY public.network_eip_claims
    ADD CONSTRAINT network_eip_claims_pkey PRIMARY KEY (tenant_id, claim_id);

ALTER TABLE ONLY public.network_eips
    ADD CONSTRAINT network_eips_eip_id_key UNIQUE (eip_id);

ALTER TABLE ONLY public.network_eips
    ADD CONSTRAINT network_eips_pkey PRIMARY KEY (tenant_id, eip_id);

ALTER TABLE ONLY public.network_eips
    ADD CONSTRAINT network_eips_tenant_id_cluster_id_namespace_eip_id_key UNIQUE (tenant_id, cluster_id, namespace, eip_id);

ALTER TABLE ONLY public.network_eips
    ADD CONSTRAINT network_eips_tenant_id_cluster_id_namespace_eip_id_scope_key UNIQUE (tenant_id, cluster_id, namespace, eip_id, scope);

ALTER TABLE ONLY public.network_eips
    ADD CONSTRAINT network_eips_tenant_id_cluster_id_namespace_eip_id_system_o_key UNIQUE (tenant_id, cluster_id, namespace, eip_id, system_owner_vpc);

ALTER TABLE ONLY public.network_idempotency
    ADD CONSTRAINT network_idempotency_pkey PRIMARY KEY (tenant_id, operation_kind, idempotency_key);

ALTER TABLE ONLY public.network_lb_capabilities
    ADD CONSTRAINT network_lb_capabilities_pkey PRIMARY KEY (cluster_id);

ALTER TABLE ONLY public.network_lb_components
    ADD CONSTRAINT network_lb_components_cluster_id_namespace_kind_provider_na_key UNIQUE (cluster_id, namespace, kind, provider_name);

ALTER TABLE ONLY public.network_lb_components
    ADD CONSTRAINT network_lb_components_pkey PRIMARY KEY (tenant_id, lb_id, component_id);

ALTER TABLE ONLY public.network_lb_configuration_listeners
    ADD CONSTRAINT network_lb_configuration_list_tenant_id_lb_id_config_versio_key UNIQUE (tenant_id, lb_id, config_version, port);

ALTER TABLE ONLY public.network_lb_configuration_listeners
    ADD CONSTRAINT network_lb_configuration_listeners_pkey PRIMARY KEY (tenant_id, lb_id, config_version, listener_id);

ALTER TABLE ONLY public.network_lb_configuration_members
    ADD CONSTRAINT network_lb_configuration_members_pkey PRIMARY KEY (tenant_id, lb_id, config_version, member_id);

ALTER TABLE ONLY public.network_lb_configurations
    ADD CONSTRAINT network_lb_configurations_pkey PRIMARY KEY (tenant_id, lb_id, config_version);

ALTER TABLE ONLY public.network_lb_configurations
    ADD CONSTRAINT network_lb_configurations_tenant_id_cluster_id_namespace_lb_key UNIQUE (tenant_id, cluster_id, namespace, lb_id, config_version);

ALTER TABLE ONLY public.network_lb_listener_members
    ADD CONSTRAINT network_lb_listener_members_pkey PRIMARY KEY (tenant_id, lb_id, config_version, listener_id, member_id);

ALTER TABLE ONLY public.network_lb_listeners
    ADD CONSTRAINT network_lb_listeners_pkey PRIMARY KEY (tenant_id, lb_id, listener_id);

ALTER TABLE ONLY public.network_lb_listeners
    ADD CONSTRAINT network_lb_listeners_tenant_id_cluster_id_namespace_lb_id_l_key UNIQUE (tenant_id, cluster_id, namespace, lb_id, listener_id);

ALTER TABLE ONLY public.network_lb_listeners
    ADD CONSTRAINT network_lb_listeners_tenant_id_lb_id_name_key UNIQUE (tenant_id, lb_id, name);

ALTER TABLE ONLY public.network_lb_listeners
    ADD CONSTRAINT network_lb_listeners_tenant_id_listener_id_key UNIQUE (tenant_id, listener_id);

ALTER TABLE ONLY public.network_lb_members
    ADD CONSTRAINT network_lb_members_pkey PRIMARY KEY (tenant_id, lb_id, member_id);

ALTER TABLE ONLY public.network_lb_members
    ADD CONSTRAINT network_lb_members_tenant_id_cluster_id_namespace_lb_id_mem_key UNIQUE (tenant_id, cluster_id, namespace, lb_id, member_id);

ALTER TABLE ONLY public.network_lb_retired_bindings
    ADD CONSTRAINT network_lb_retired_bindings_pkey PRIMARY KEY (tenant_id, lb_id, binding_id);

ALTER TABLE ONLY public.network_lb_retired_bindings
    ADD CONSTRAINT network_lb_retired_bindings_tenant_id_cluster_id_namespace__key UNIQUE (tenant_id, cluster_id, namespace, lb_id, binding_id);

ALTER TABLE ONLY public.network_lb_subnet_refs
    ADD CONSTRAINT network_lb_subnet_refs_pkey PRIMARY KEY (tenant_id, lb_id, subnet_id);

ALTER TABLE ONLY public.network_lb_vip_intents
    ADD CONSTRAINT network_lb_vip_intents_pkey PRIMARY KEY (tenant_id, lb_id);

ALTER TABLE ONLY public.network_legacy_device_retirement_history
    ADD CONSTRAINT network_legacy_device_retirement_history_pkey PRIMARY KEY (history_id);

ALTER TABLE ONLY public.network_legacy_device_retirement_idempotency
    ADD CONSTRAINT network_legacy_device_retirement_idempotency_pkey PRIMARY KEY (cluster_id, idempotency_key);

ALTER TABLE ONLY public.network_legacy_device_retirements
    ADD CONSTRAINT network_legacy_device_retirements_operation_id_key UNIQUE (operation_id);

ALTER TABLE ONLY public.network_legacy_device_retirements
    ADD CONSTRAINT network_legacy_device_retirements_pkey PRIMARY KEY (resource_id);

ALTER TABLE ONLY public.network_legacy_device_retirements
    ADD CONSTRAINT network_legacy_device_retirements_resource_id_operation_id_key UNIQUE (resource_id, operation_id);

ALTER TABLE ONLY public.network_load_balancers
    ADD CONSTRAINT network_load_balancers_lb_id_key UNIQUE (lb_id);

ALTER TABLE ONLY public.network_load_balancers
    ADD CONSTRAINT network_load_balancers_pkey PRIMARY KEY (tenant_id, lb_id);

ALTER TABLE ONLY public.network_load_balancers
    ADD CONSTRAINT network_load_balancers_tenant_id_cluster_id_namespace_lb_i_key1 UNIQUE (tenant_id, cluster_id, namespace, lb_id, public_eip_id);

ALTER TABLE ONLY public.network_load_balancers
    ADD CONSTRAINT network_load_balancers_tenant_id_cluster_id_namespace_lb_i_key2 UNIQUE (tenant_id, cluster_id, namespace, lb_id, vpc_id, subnet_id, private_ip);

ALTER TABLE ONLY public.network_load_balancers
    ADD CONSTRAINT network_load_balancers_tenant_id_cluster_id_namespace_lb_i_key3 UNIQUE (tenant_id, cluster_id, namespace, lb_id, vpc_id);

ALTER TABLE ONLY public.network_load_balancers
    ADD CONSTRAINT network_load_balancers_tenant_id_cluster_id_namespace_lb_id_key UNIQUE (tenant_id, cluster_id, namespace, lb_id);

ALTER TABLE ONLY public.network_operations
    ADD CONSTRAINT network_operations_pkey PRIMARY KEY (tenant_id, operation_id);

ALTER TABLE ONLY public.network_operations
    ADD CONSTRAINT network_operations_tenant_id_eip_id_operation_id_key UNIQUE (tenant_id, eip_id, operation_id);

ALTER TABLE ONLY public.network_operations
    ADD CONSTRAINT network_operations_tenant_id_eip_id_operation_id_kind_key UNIQUE (tenant_id, eip_id, operation_id, kind);

ALTER TABLE ONLY public.network_operations
    ADD CONSTRAINT network_operations_tenant_id_lb_id_operation_id_key UNIQUE (tenant_id, lb_id, operation_id);

ALTER TABLE ONLY public.network_operations
    ADD CONSTRAINT network_operations_tenant_id_lb_id_operation_id_kind_key UNIQUE (tenant_id, lb_id, operation_id, kind);

ALTER TABLE ONLY public.network_operations
    ADD CONSTRAINT network_operations_tenant_id_lb_id_operation_id_state_key UNIQUE (tenant_id, lb_id, operation_id, state);

ALTER TABLE ONLY public.network_operations
    ADD CONSTRAINT network_operations_tenant_id_snat_id_operation_id_key UNIQUE (tenant_id, snat_id, operation_id);

ALTER TABLE ONLY public.network_operations
    ADD CONSTRAINT network_operations_tenant_id_snat_id_operation_id_kind_key UNIQUE (tenant_id, snat_id, operation_id, kind);

ALTER TABLE ONLY public.network_operations
    ADD CONSTRAINT network_operations_tenant_id_subnet_id_operation_id_key UNIQUE (tenant_id, subnet_id, operation_id);

ALTER TABLE ONLY public.network_operations
    ADD CONSTRAINT network_operations_tenant_id_subnet_id_operation_id_kind_key UNIQUE (tenant_id, subnet_id, operation_id, kind);

ALTER TABLE ONLY public.network_operations
    ADD CONSTRAINT network_operations_tenant_id_vnic_id_operation_id_key UNIQUE (tenant_id, vnic_id, operation_id);

ALTER TABLE ONLY public.network_operations
    ADD CONSTRAINT network_operations_tenant_id_vnic_id_operation_id_kind_key UNIQUE (tenant_id, vnic_id, operation_id, kind);

ALTER TABLE ONLY public.network_operations
    ADD CONSTRAINT network_operations_tenant_id_vpc_id_operation_id_key UNIQUE (tenant_id, vpc_id, operation_id);

ALTER TABLE ONLY public.network_operations
    ADD CONSTRAINT network_operations_tenant_id_vpc_id_operation_id_kind_key UNIQUE (tenant_id, vpc_id, operation_id, kind);

ALTER TABLE ONLY public.network_platform_history
    ADD CONSTRAINT network_platform_history_pkey PRIMARY KEY (history_id);

ALTER TABLE ONLY public.network_platform_idempotency
    ADD CONSTRAINT network_platform_idempotency_pkey PRIMARY KEY (cluster_id, operation_kind, idempotency_key);

ALTER TABLE ONLY public.network_platform_network_observations
    ADD CONSTRAINT network_platform_network_observations_pkey PRIMARY KEY (resource_id);

ALTER TABLE ONLY public.network_platform_network_observations
    ADD CONSTRAINT network_platform_network_observations_subnet_id_key UNIQUE (subnet_id);

ALTER TABLE ONLY public.network_platform_network_observations
    ADD CONSTRAINT network_platform_network_observations_vpc_id_key UNIQUE (vpc_id);

ALTER TABLE ONLY public.network_platform_operations
    ADD CONSTRAINT network_platform_operations_pkey PRIMARY KEY (operation_id);

ALTER TABLE ONLY public.network_platform_operations
    ADD CONSTRAINT network_platform_operations_resource_id_operation_id_key UNIQUE (resource_id, operation_id);

ALTER TABLE ONLY public.network_platform_operations
    ADD CONSTRAINT network_platform_operations_resource_id_operation_id_kind_key UNIQUE (resource_id, operation_id, kind);

ALTER TABLE ONLY public.network_platform_reconciliations
    ADD CONSTRAINT network_platform_reconciliations_pkey PRIMARY KEY (resource_id);

ALTER TABLE ONLY public.network_platform_resources
    ADD CONSTRAINT network_platform_resources_binding_id_key UNIQUE (binding_id);

ALTER TABLE ONLY public.network_platform_resources
    ADD CONSTRAINT network_platform_resources_cluster_id_kind_provider_name_key UNIQUE (cluster_id, kind, provider_name);

ALTER TABLE ONLY public.network_platform_resources
    ADD CONSTRAINT network_platform_resources_cluster_id_resource_id_key UNIQUE (cluster_id, resource_id);

ALTER TABLE ONLY public.network_platform_resources
    ADD CONSTRAINT network_platform_resources_cluster_id_resource_id_kind_key UNIQUE (cluster_id, resource_id, kind);

ALTER TABLE ONLY public.network_platform_resources
    ADD CONSTRAINT network_platform_resources_pkey PRIMARY KEY (resource_id);

ALTER TABLE ONLY public.network_platform_subnets
    ADD CONSTRAINT network_platform_subnets_binding_id_key UNIQUE (binding_id);

ALTER TABLE ONLY public.network_platform_subnets
    ADD CONSTRAINT network_platform_subnets_cluster_id_namespace_provider_name_key UNIQUE (cluster_id, namespace, provider_name);

ALTER TABLE ONLY public.network_platform_subnets
    ADD CONSTRAINT network_platform_subnets_pkey PRIMARY KEY (subnet_id);

ALTER TABLE ONLY public.network_platform_subnets
    ADD CONSTRAINT network_platform_subnets_vpc_id_subnet_id_binding_id_key UNIQUE (vpc_id, subnet_id, binding_id);

ALTER TABLE ONLY public.network_platform_subnets
    ADD CONSTRAINT network_platform_subnets_vpc_id_subnet_id_key UNIQUE (vpc_id, subnet_id);

ALTER TABLE ONLY public.network_platform_vpcs
    ADD CONSTRAINT network_platform_vpcs_cluster_id_key UNIQUE (cluster_id);

ALTER TABLE ONLY public.network_platform_vpcs
    ADD CONSTRAINT network_platform_vpcs_cluster_id_vpc_id_key UNIQUE (cluster_id, vpc_id);

ALTER TABLE ONLY public.network_platform_vpcs
    ADD CONSTRAINT network_platform_vpcs_pkey PRIMARY KEY (vpc_id);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_cluster_id_resource_kind_namespac_key UNIQUE (cluster_id, resource_kind, namespace, provider_name);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_pkey PRIMARY KEY (tenant_id, binding_id);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_tenant_id_binding_id_key UNIQUE (tenant_id, binding_id);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_tenant_id_cluster_id_namespace_su_key UNIQUE (tenant_id, cluster_id, namespace, subnet_id);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_tenant_id_cluster_id_namespace_v_key1 UNIQUE (tenant_id, cluster_id, namespace, vpc_id, binding_id);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_tenant_id_cluster_id_namespace_vp_key UNIQUE (tenant_id, cluster_id, namespace, vpc_id);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_tenant_id_eip_id_key UNIQUE (tenant_id, eip_id);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_tenant_id_lb_id_key UNIQUE (tenant_id, lb_id);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_tenant_id_snat_id_key UNIQUE (tenant_id, snat_id);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_tenant_id_subnet_id_binding_id_key UNIQUE (tenant_id, subnet_id, binding_id);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_tenant_id_subnet_id_binding_id_key1 UNIQUE (tenant_id, subnet_id, binding_id);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_tenant_id_subnet_id_key UNIQUE (tenant_id, subnet_id);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_tenant_id_vnic_id_key UNIQUE (tenant_id, vnic_id);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_tenant_id_vpc_id_key UNIQUE (tenant_id, vpc_id);

ALTER TABLE ONLY public.network_public_pools
    ADD CONSTRAINT network_public_pools_cluster_id_resource_id_config_revisio_key1 UNIQUE (cluster_id, resource_id, config_revision, scope);

ALTER TABLE ONLY public.network_public_pools
    ADD CONSTRAINT network_public_pools_cluster_id_resource_id_config_revision_key UNIQUE (cluster_id, resource_id, config_revision);

ALTER TABLE ONLY public.network_public_pools
    ADD CONSTRAINT network_public_pools_cluster_id_resource_id_key UNIQUE (cluster_id, resource_id);

ALTER TABLE ONLY public.network_public_pools
    ADD CONSTRAINT network_public_pools_cluster_id_resource_id_scope_key UNIQUE (cluster_id, resource_id, scope);

ALTER TABLE ONLY public.network_public_pools
    ADD CONSTRAINT network_public_pools_pkey PRIMARY KEY (resource_id);

ALTER TABLE ONLY public.network_reconciliations
    ADD CONSTRAINT network_reconciliations_pkey PRIMARY KEY (tenant_id, reconciliation_id);

ALTER TABLE ONLY public.network_reconciliations
    ADD CONSTRAINT network_reconciliations_tenant_id_eip_id_key UNIQUE (tenant_id, eip_id);

ALTER TABLE ONLY public.network_reconciliations
    ADD CONSTRAINT network_reconciliations_tenant_id_lb_id_key UNIQUE (tenant_id, lb_id);

ALTER TABLE ONLY public.network_reconciliations
    ADD CONSTRAINT network_reconciliations_tenant_id_snat_id_key UNIQUE (tenant_id, snat_id);

ALTER TABLE ONLY public.network_reconciliations
    ADD CONSTRAINT network_reconciliations_tenant_id_subnet_id_key UNIQUE (tenant_id, subnet_id);

ALTER TABLE ONLY public.network_reconciliations
    ADD CONSTRAINT network_reconciliations_tenant_id_vnic_id_key UNIQUE (tenant_id, vnic_id);

ALTER TABLE ONLY public.network_reconciliations
    ADD CONSTRAINT network_reconciliations_tenant_id_vpc_id_key UNIQUE (tenant_id, vpc_id);

ALTER TABLE ONLY public.network_resource_history
    ADD CONSTRAINT network_resource_history_pkey PRIMARY KEY (tenant_id, history_id);

ALTER TABLE ONLY public.network_security_group_idempotency
    ADD CONSTRAINT network_security_group_idempotency_pkey PRIMARY KEY (tenant_id, action, idempotency_key);

ALTER TABLE ONLY public.network_security_group_operations
    ADD CONSTRAINT network_security_group_operations_pkey PRIMARY KEY (tenant_id, operation_id);

ALTER TABLE ONLY public.network_security_group_reconciliations
    ADD CONSTRAINT network_security_group_reconciliations_pkey PRIMARY KEY (tenant_id, target_type, target_id);

ALTER TABLE ONLY public.network_security_group_references
    ADD CONSTRAINT network_security_group_references_pkey PRIMARY KEY (tenant_id, target_type, target_id, security_group_id);

ALTER TABLE ONLY public.network_security_group_targets
    ADD CONSTRAINT network_security_group_targets_pkey PRIMARY KEY (tenant_id, target_type, target_id);

ALTER TABLE ONLY public.network_security_groups
    ADD CONSTRAINT network_security_groups_pkey PRIMARY KEY (tenant_id, security_group_id);

ALTER TABLE ONLY public.network_snat_bindings
    ADD CONSTRAINT network_snat_bindings_pkey PRIMARY KEY (tenant_id, snat_id);

ALTER TABLE ONLY public.network_snat_bindings
    ADD CONSTRAINT network_snat_bindings_snat_id_key UNIQUE (snat_id);

ALTER TABLE ONLY public.network_snat_bindings
    ADD CONSTRAINT network_snat_bindings_tenant_id_cluster_id_namespace_snat__key1 UNIQUE (tenant_id, cluster_id, namespace, snat_id, eip_id);

ALTER TABLE ONLY public.network_snat_bindings
    ADD CONSTRAINT network_snat_bindings_tenant_id_cluster_id_namespace_snat__key2 UNIQUE (tenant_id, cluster_id, namespace, snat_id, vpc_id, eip_id, purpose);

ALTER TABLE ONLY public.network_snat_bindings
    ADD CONSTRAINT network_snat_bindings_tenant_id_cluster_id_namespace_snat_i_key UNIQUE (tenant_id, cluster_id, namespace, snat_id);

ALTER TABLE ONLY public.network_subnets
    ADD CONSTRAINT network_subnets_pkey PRIMARY KEY (tenant_id, subnet_id);

ALTER TABLE ONLY public.network_subnets
    ADD CONSTRAINT network_subnets_subnet_id_key UNIQUE (subnet_id);

ALTER TABLE ONLY public.network_subnets
    ADD CONSTRAINT network_subnets_tenant_id_vpc_id_subnet_id_key UNIQUE (tenant_id, vpc_id, subnet_id);

ALTER TABLE ONLY public.network_tenant_namespaces
    ADD CONSTRAINT network_tenant_namespaces_cluster_id_namespace_key UNIQUE (cluster_id, namespace);

ALTER TABLE ONLY public.network_tenant_namespaces
    ADD CONSTRAINT network_tenant_namespaces_pkey PRIMARY KEY (tenant_id, cluster_id);

ALTER TABLE ONLY public.network_tenant_namespaces
    ADD CONSTRAINT network_tenant_namespaces_tenant_id_cluster_id_namespace_key UNIQUE (tenant_id, cluster_id, namespace);

ALTER TABLE ONLY public.network_virtual_switch_history
    ADD CONSTRAINT network_virtual_switch_history_pkey PRIMARY KEY (history_id);

ALTER TABLE ONLY public.network_virtual_switch_idempotency
    ADD CONSTRAINT network_virtual_switch_idempotency_pkey PRIMARY KEY (operation_kind, idempotency_key);

ALTER TABLE ONLY public.network_virtual_switch_operations
    ADD CONSTRAINT network_virtual_switch_operations_pkey PRIMARY KEY (operation_id);

ALTER TABLE ONLY public.network_virtual_switch_operations
    ADD CONSTRAINT network_virtual_switch_operations_resource_id_operation_id_key UNIQUE (resource_id, operation_id);

ALTER TABLE ONLY public.network_virtual_switch_reconciliations
    ADD CONSTRAINT network_virtual_switch_reconciliations_pkey PRIMARY KEY (resource_id);

ALTER TABLE ONLY public.network_virtual_switches
    ADD CONSTRAINT network_virtual_switches_binding_id_key UNIQUE (binding_id);

ALTER TABLE ONLY public.network_virtual_switches
    ADD CONSTRAINT network_virtual_switches_pkey PRIMARY KEY (resource_id);

ALTER TABLE ONLY public.network_virtual_switches
    ADD CONSTRAINT network_virtual_switches_resource_id_cluster_id_key UNIQUE (resource_id, cluster_id);

ALTER TABLE ONLY public.network_vlan_networks
    ADD CONSTRAINT network_vlan_networks_cluster_id_resource_id_key UNIQUE (cluster_id, resource_id);

ALTER TABLE ONLY public.network_vlan_networks
    ADD CONSTRAINT network_vlan_networks_pkey PRIMARY KEY (resource_id);

ALTER TABLE ONLY public.network_vm_namespaces
    ADD CONSTRAINT network_vm_namespaces_cluster_id_namespace_nad_name_key UNIQUE (cluster_id, namespace, nad_name);

ALTER TABLE ONLY public.network_vm_namespaces
    ADD CONSTRAINT network_vm_namespaces_management_id_key UNIQUE (management_id);

ALTER TABLE ONLY public.network_vm_namespaces
    ADD CONSTRAINT network_vm_namespaces_pkey PRIMARY KEY (tenant_id, cluster_id);

ALTER TABLE ONLY public.network_vnic_bindings
    ADD CONSTRAINT network_vnic_bindings_pkey PRIMARY KEY (tenant_id, binding_id);

ALTER TABLE ONLY public.network_vnic_bindings
    ADD CONSTRAINT network_vnic_bindings_tenant_id_consumer_kind_consumer_id_s_key UNIQUE (tenant_id, consumer_kind, consumer_id, slot, operation_id, vnic_id);

ALTER TABLE ONLY public.network_vnics
    ADD CONSTRAINT network_vnics_pkey PRIMARY KEY (tenant_id, vnic_id);

ALTER TABLE ONLY public.network_vnics
    ADD CONSTRAINT network_vnics_vnic_id_key UNIQUE (vnic_id);

ALTER TABLE ONLY public.network_vpc_base_connectivity
    ADD CONSTRAINT network_vpc_base_connectivity_pkey PRIMARY KEY (tenant_id, vpc_id);

ALTER TABLE ONLY public.network_vpc_base_connectivity
    ADD CONSTRAINT network_vpc_base_connectivity_tenant_id_eip_id_key UNIQUE (tenant_id, eip_id);

ALTER TABLE ONLY public.network_vpc_base_connectivity
    ADD CONSTRAINT network_vpc_base_connectivity_tenant_id_snat_id_key UNIQUE (tenant_id, snat_id);

ALTER TABLE ONLY public.network_vpcs
    ADD CONSTRAINT network_vpcs_pkey PRIMARY KEY (tenant_id, vpc_id);

ALTER TABLE ONLY public.network_vpcs
    ADD CONSTRAINT network_vpcs_vpc_id_key UNIQUE (vpc_id);

CREATE UNIQUE INDEX network_active_pool_vlan ON public.network_public_pools USING btree (cluster_id, vlan_network_id) WHERE ((NOT retired) AND (vlan_network_id IS NOT NULL));

CREATE UNIQUE INDEX network_active_vlan_device ON public.network_vlan_networks USING btree (cluster_id, device_id, vlan_id) WHERE (NOT retired);

CREATE UNIQUE INDEX network_attachment_active_slot ON public.network_attachments USING btree (tenant_id, instance_id, slot) WHERE (state <> 'released'::text);

CREATE INDEX network_attachment_current_pod ON public.network_attachments USING btree (cluster_id, namespace, pod_name) WHERE ((state <> 'released'::text) AND (pod_name <> ''::text));

CREATE INDEX network_attachment_current_vnic ON public.network_attachments USING btree (cluster_id, namespace, current_vnic_name) WHERE ((state <> 'released'::text) AND (current_vnic_name <> ''::text));

CREATE INDEX network_attachment_due ON public.network_attachments USING btree (next_check_at, lease_until);

CREATE INDEX network_attachment_due_parent ON public.network_attachments USING btree (next_check_at, tenant_id, vpc_id, subnet_id);

CREATE INDEX network_attachment_subnet ON public.network_attachments USING btree (tenant_id, subnet_id);

CREATE INDEX network_attachment_vpc_active ON public.network_attachments USING btree (tenant_id, vpc_id) WHERE (state <> 'released'::text);

CREATE INDEX network_attachments_platform_subnet ON public.network_attachments USING btree (tenant_id, platform_subnet_id) WHERE (state <> 'released'::text);

CREATE INDEX network_attachments_platform_vpc ON public.network_attachments USING btree (tenant_id, platform_vpc_id) WHERE (state <> 'released'::text);

CREATE UNIQUE INDEX network_default_vpc_egress_active_name ON public.network_default_vpc_egresses USING btree (cluster_id, name) WHERE (retired_at IS NULL);

CREATE UNIQUE INDEX network_default_vpc_egress_active_operation ON public.network_default_vpc_egress_operations USING btree (resource_id) WHERE (completed_at IS NULL);

CREATE UNIQUE INDEX network_default_vpc_egress_active_vpc ON public.network_default_vpc_egresses USING btree (cluster_id, default_vpc_namespace, default_vpc_name) WHERE (retired_at IS NULL);

CREATE INDEX network_default_vpc_egress_due ON public.network_default_vpc_egresses USING btree (next_run_at) WHERE (retired_at IS NULL);

CREATE UNIQUE INDEX network_device_active_slot ON public.network_device_adoptions USING btree (cluster_id, device_name) WHERE (NOT retired);

CREATE UNIQUE INDEX network_eip_claim_active ON public.network_eip_claims USING btree (tenant_id, eip_id) WHERE (released_at IS NULL);

CREATE UNIQUE INDEX network_eip_claim_lb ON public.network_eip_claims USING btree (tenant_id, lb_id) WHERE (released_at IS NULL);

CREATE UNIQUE INDEX network_eip_claim_snat ON public.network_eip_claims USING btree (tenant_id, snat_id) WHERE (released_at IS NULL);

CREATE INDEX network_eips_page ON public.network_eips USING btree (tenant_id, created_at DESC, eip_id DESC);

CREATE INDEX network_eips_pool ON public.network_eips USING btree (cluster_id, pool_id) WHERE (state <> 'deleted'::text);

CREATE UNIQUE INDEX network_lb_backend_component ON public.network_lb_components USING btree (tenant_id, lb_id, member_id) WHERE (member_id IS NOT NULL);

CREATE UNIQUE INDEX network_lb_one_active_envoy_proxy ON public.network_lb_components USING btree (tenant_id, lb_id) WHERE ((kind = 'envoy_proxy'::text) AND (deleted_at IS NULL));

CREATE INDEX network_lb_page ON public.network_load_balancers USING btree (tenant_id, created_at DESC, lb_id DESC);

CREATE UNIQUE INDEX network_lb_route_policy ON public.network_lb_components USING btree (tenant_id, lb_id, listener_id, kind) WHERE ((listener_id IS NOT NULL) AND (deleted_at IS NULL));

CREATE INDEX network_lb_subnet_occupied ON public.network_lb_subnet_refs USING btree (tenant_id, subnet_id) WHERE (released_at IS NULL);

CREATE UNIQUE INDEX network_lb_vip_active ON public.network_lb_vip_intents USING btree (tenant_id, cluster_id, vpc_id, address) WHERE (released_at IS NULL);

CREATE INDEX network_legacy_device_retirements_due ON public.network_legacy_device_retirements USING btree (next_run_at) WHERE (state <> 'retired'::text);

CREATE UNIQUE INDEX network_operations_eip_id_active ON public.network_operations USING btree (tenant_id, eip_id) WHERE (completed_at IS NULL);

CREATE UNIQUE INDEX network_operations_lb_active ON public.network_operations USING btree (tenant_id, lb_id) WHERE (completed_at IS NULL);

CREATE UNIQUE INDEX network_operations_one_active ON public.network_operations USING btree (tenant_id, vpc_id) WHERE (state <> ALL (ARRAY['succeeded'::text, 'failed'::text]));

CREATE UNIQUE INDEX network_operations_snat_id_active ON public.network_operations USING btree (tenant_id, snat_id) WHERE (completed_at IS NULL);

CREATE UNIQUE INDEX network_operations_subnet_active ON public.network_operations USING btree (tenant_id, subnet_id) WHERE (state <> ALL (ARRAY['succeeded'::text, 'failed'::text]));

CREATE UNIQUE INDEX network_operations_vnic_active ON public.network_operations USING btree (tenant_id, vnic_id) WHERE (state <> ALL (ARRAY['succeeded'::text, 'failed'::text]));

CREATE UNIQUE INDEX network_owned_pool_gateway ON public.network_public_pools USING btree (cluster_id, gateway_id) WHERE managed_gateway;

CREATE INDEX network_platform_network_observations_due ON public.network_platform_network_observations USING btree (next_run_at, resource_id);

CREATE UNIQUE INDEX network_platform_operations_active ON public.network_platform_operations USING btree (resource_id) WHERE (completed_at IS NULL);

CREATE INDEX network_platform_reconciliations_due ON public.network_platform_reconciliations USING btree (next_run_at);

CREATE INDEX network_platform_subnets_directory ON public.network_platform_subnets USING btree (vpc_id, created_at DESC, subnet_id DESC) WHERE published;

CREATE INDEX network_reconciliations_due ON public.network_reconciliations USING btree (next_run_at);

CREATE INDEX network_security_group_due ON public.network_security_group_reconciliations USING btree (next_run_at);

CREATE INDEX network_snat_bindings_page ON public.network_snat_bindings USING btree (tenant_id, created_at DESC, snat_id DESC);

CREATE UNIQUE INDEX network_snat_eip_occupied ON public.network_snat_bindings USING btree (tenant_id, eip_id) WHERE (state <> 'deleted'::text);

CREATE UNIQUE INDEX network_snat_vpc_occupied ON public.network_snat_bindings USING btree (tenant_id, vpc_id, purpose) WHERE (state <> 'deleted'::text);

CREATE INDEX network_subnets_page ON public.network_subnets USING btree (tenant_id, created_at DESC, subnet_id DESC);

CREATE INDEX network_subnets_parent ON public.network_subnets USING btree (tenant_id, vpc_id) WHERE (state <> 'deleted'::text);

CREATE UNIQUE INDEX network_virtual_switch_active_name ON public.network_virtual_switches USING btree (name) WHERE (state <> 'deleted'::text);

CREATE UNIQUE INDEX network_virtual_switch_active_operation ON public.network_virtual_switch_operations USING btree (resource_id) WHERE (completed_at IS NULL);

CREATE INDEX network_virtual_switch_due ON public.network_virtual_switch_reconciliations USING btree (next_run_at);

CREATE INDEX network_virtual_switch_page ON public.network_virtual_switches USING btree (created_at DESC, resource_id DESC);

CREATE INDEX network_vnic_bindings_active ON public.network_vnic_bindings USING btree (tenant_id, vnic_id) WHERE (released_at IS NULL);

CREATE UNIQUE INDEX network_vnics_manual_mac_unique ON public.network_vnics USING btree (tenant_id, subnet_id, lower(requested_mac)) WHERE ((state <> 'deleted'::text) AND (requested_mac <> ''::text));

CREATE INDEX network_vnics_page ON public.network_vnics USING btree (tenant_id, created_at DESC, vnic_id DESC);

CREATE UNIQUE INDEX network_vnics_platform_manual_mac_unique ON public.network_vnics USING btree (platform_subnet_id, lower(requested_mac)) WHERE ((platform_subnet_id IS NOT NULL) AND (state <> 'deleted'::text) AND (requested_mac <> ''::text));

CREATE INDEX network_vnics_platform_subnet ON public.network_vnics USING btree (tenant_id, platform_subnet_id) WHERE (state <> 'deleted'::text);

CREATE INDEX network_vnics_subnet ON public.network_vnics USING btree (tenant_id, subnet_id) WHERE (state <> 'deleted'::text);

CREATE INDEX network_vpcs_page ON public.network_vpcs USING btree (tenant_id, created_at DESC, vpc_id DESC);

CREATE TRIGGER network_lb_retirement_immutable BEFORE DELETE OR UPDATE ON public.network_lb_retired_bindings FOR EACH ROW EXECUTE FUNCTION public.network_lb_retirement_is_immutable();

ALTER TABLE ONLY public.network_attachment_consumer_snapshots
    ADD CONSTRAINT network_attachment_consumer_snapsh_tenant_id_attachment_id_fkey FOREIGN KEY (tenant_id, attachment_id) REFERENCES public.network_attachments(tenant_id, attachment_id);

ALTER TABLE ONLY public.network_attachment_history
    ADD CONSTRAINT network_attachment_history_tenant_id_attachment_id_fkey FOREIGN KEY (tenant_id, attachment_id) REFERENCES public.network_attachments(tenant_id, attachment_id);

ALTER TABLE ONLY public.network_attachments
    ADD CONSTRAINT network_attachments_platform_vpc_id_platform_subnet_id_bin_fkey FOREIGN KEY (platform_vpc_id, platform_subnet_id, binding_id) REFERENCES public.network_platform_subnets(vpc_id, subnet_id, binding_id);

ALTER TABLE ONLY public.network_attachments
    ADD CONSTRAINT network_attachments_tenant_id_subnet_id_binding_id_fkey FOREIGN KEY (tenant_id, subnet_id, binding_id) REFERENCES public.network_provider_bindings(tenant_id, subnet_id, binding_id);

ALTER TABLE ONLY public.network_attachments
    ADD CONSTRAINT network_attachments_tenant_id_vpc_id_subnet_id_fkey FOREIGN KEY (tenant_id, vpc_id, subnet_id) REFERENCES public.network_subnets(tenant_id, vpc_id, subnet_id);

ALTER TABLE ONLY public.network_base_backfill_candidates
    ADD CONSTRAINT network_base_backfill_candida_tenant_id_cluster_id_namespa_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, vpc_id, binding_id) REFERENCES public.network_provider_bindings(tenant_id, cluster_id, namespace, vpc_id, binding_id);

ALTER TABLE ONLY public.network_base_backfill_candidates
    ADD CONSTRAINT network_base_backfill_candida_tenant_id_vpc_id_operation_i_fkey FOREIGN KEY (tenant_id, vpc_id, operation_id) REFERENCES public.network_operations(tenant_id, vpc_id, operation_id);

ALTER TABLE ONLY public.network_base_backfill_candidates
    ADD CONSTRAINT network_base_backfill_candidates_run_id_cluster_id_fkey FOREIGN KEY (run_id, cluster_id) REFERENCES public.network_base_backfill_runs(run_id, cluster_id);

ALTER TABLE ONLY public.network_base_backfill_candidates
    ADD CONSTRAINT network_base_backfill_candidates_tenant_id_vpc_id_fkey FOREIGN KEY (tenant_id, vpc_id) REFERENCES public.network_vpcs(tenant_id, vpc_id);

ALTER TABLE ONLY public.network_base_backfill_runs
    ADD CONSTRAINT network_base_backfill_runs_cluster_id_pool_id_pool_revisio_fkey FOREIGN KEY (cluster_id, pool_id, pool_revision, scope) REFERENCES public.network_public_pools(cluster_id, resource_id, config_revision, scope);

ALTER TABLE ONLY public.network_default_intranet_pools
    ADD CONSTRAINT network_default_intranet_pools_cluster_id_pool_id_scope_fkey FOREIGN KEY (cluster_id, pool_id, scope) REFERENCES public.network_public_pools(cluster_id, resource_id, scope);

ALTER TABLE ONLY public.network_default_public_pools
    ADD CONSTRAINT network_default_public_pools_cluster_id_pool_id_fkey FOREIGN KEY (cluster_id, pool_id) REFERENCES public.network_public_pools(cluster_id, resource_id);

ALTER TABLE ONLY public.network_default_public_pools
    ADD CONSTRAINT network_default_public_pools_cluster_id_pool_id_scope_fkey FOREIGN KEY (cluster_id, pool_id, scope) REFERENCES public.network_public_pools(cluster_id, resource_id, scope);

ALTER TABLE ONLY public.network_default_vpc_egress_history
    ADD CONSTRAINT network_default_vpc_egress_histor_resource_id_operation_id_fkey FOREIGN KEY (resource_id, operation_id) REFERENCES public.network_default_vpc_egress_operations(resource_id, operation_id);

ALTER TABLE ONLY public.network_default_vpc_egress_idempotency
    ADD CONSTRAINT network_default_vpc_egress_idempo_resource_id_operation_id_fkey FOREIGN KEY (resource_id, operation_id) REFERENCES public.network_default_vpc_egress_operations(resource_id, operation_id);

ALTER TABLE ONLY public.network_default_vpc_egress_idempotency
    ADD CONSTRAINT network_default_vpc_egress_idempote_cluster_id_resource_id_fkey FOREIGN KEY (cluster_id, resource_id) REFERENCES public.network_default_vpc_egresses(cluster_id, resource_id);

ALTER TABLE ONLY public.network_default_vpc_egress_operations
    ADD CONSTRAINT network_default_vpc_egress_operations_resource_id_fkey FOREIGN KEY (resource_id) REFERENCES public.network_default_vpc_egresses(resource_id);

ALTER TABLE ONLY public.network_default_vpc_egresses
    ADD CONSTRAINT network_default_vpc_egresses_cluster_id_pool_id_pool_revis_fkey FOREIGN KEY (cluster_id, pool_id, pool_revision) REFERENCES public.network_public_pools(cluster_id, resource_id, config_revision);

ALTER TABLE ONLY public.network_default_vpc_egresses
    ADD CONSTRAINT network_default_vpc_egresses_resource_id_last_operation_id_fkey FOREIGN KEY (resource_id, last_operation_id) REFERENCES public.network_default_vpc_egress_operations(resource_id, operation_id) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE ONLY public.network_device_adoptions
    ADD CONSTRAINT network_device_adoptions_cluster_id_resource_id_kind_fkey FOREIGN KEY (cluster_id, resource_id, kind) REFERENCES public.network_platform_resources(cluster_id, resource_id, kind);

ALTER TABLE ONLY public.network_device_adoptions
    ADD CONSTRAINT network_device_adoptions_switch_binding_id_fkey FOREIGN KEY (switch_binding_id) REFERENCES public.network_virtual_switches(binding_id);

ALTER TABLE ONLY public.network_device_adoptions
    ADD CONSTRAINT network_device_adoptions_virtual_switch_id_cluster_id_fkey FOREIGN KEY (virtual_switch_id, cluster_id) REFERENCES public.network_virtual_switches(resource_id, cluster_id);

ALTER TABLE ONLY public.network_egress_gateways
    ADD CONSTRAINT network_egress_gateways_cluster_id_resource_id_kind_fkey FOREIGN KEY (cluster_id, resource_id, kind) REFERENCES public.network_platform_resources(cluster_id, resource_id, kind);

ALTER TABLE ONLY public.network_eip_claims
    ADD CONSTRAINT network_eip_claims_tenant_id_cluster_id_namespace_eip_id_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, eip_id) REFERENCES public.network_eips(tenant_id, cluster_id, namespace, eip_id);

ALTER TABLE ONLY public.network_eip_claims
    ADD CONSTRAINT network_eip_claims_tenant_id_cluster_id_namespace_lb_id_ei_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, lb_id, eip_id) REFERENCES public.network_load_balancers(tenant_id, cluster_id, namespace, lb_id, public_eip_id);

ALTER TABLE ONLY public.network_eip_claims
    ADD CONSTRAINT network_eip_claims_tenant_id_cluster_id_namespace_snat_id__fkey FOREIGN KEY (tenant_id, cluster_id, namespace, snat_id, eip_id) REFERENCES public.network_snat_bindings(tenant_id, cluster_id, namespace, snat_id, eip_id);

ALTER TABLE ONLY public.network_eips
    ADD CONSTRAINT network_eips_cluster_id_pool_id_pool_revision_fkey FOREIGN KEY (cluster_id, pool_id, pool_revision) REFERENCES public.network_public_pools(cluster_id, resource_id, config_revision);

ALTER TABLE ONLY public.network_eips
    ADD CONSTRAINT network_eips_cluster_id_pool_id_pool_revision_scope_fkey FOREIGN KEY (cluster_id, pool_id, pool_revision, scope) REFERENCES public.network_public_pools(cluster_id, resource_id, config_revision, scope);

ALTER TABLE ONLY public.network_eips
    ADD CONSTRAINT network_eips_tenant_id_cluster_id_namespace_fkey FOREIGN KEY (tenant_id, cluster_id, namespace) REFERENCES public.network_tenant_namespaces(tenant_id, cluster_id, namespace);

ALTER TABLE ONLY public.network_eips
    ADD CONSTRAINT network_eips_tenant_id_cluster_id_namespace_system_owner_v_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, system_owner_vpc) REFERENCES public.network_provider_bindings(tenant_id, cluster_id, namespace, vpc_id);

ALTER TABLE ONLY public.network_eips
    ADD CONSTRAINT network_eips_tenant_id_eip_id_last_operation_id_fkey FOREIGN KEY (tenant_id, eip_id, last_operation_id) REFERENCES public.network_operations(tenant_id, eip_id, operation_id) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE ONLY public.network_idempotency
    ADD CONSTRAINT network_idempotency_tenant_id_eip_id_fkey FOREIGN KEY (tenant_id, eip_id) REFERENCES public.network_eips(tenant_id, eip_id);

ALTER TABLE ONLY public.network_idempotency
    ADD CONSTRAINT network_idempotency_tenant_id_eip_id_operation_id_operatio_fkey FOREIGN KEY (tenant_id, eip_id, operation_id, operation_kind) REFERENCES public.network_operations(tenant_id, eip_id, operation_id, kind);

ALTER TABLE ONLY public.network_idempotency
    ADD CONSTRAINT network_idempotency_tenant_id_lb_id_fkey FOREIGN KEY (tenant_id, lb_id) REFERENCES public.network_load_balancers(tenant_id, lb_id);

ALTER TABLE ONLY public.network_idempotency
    ADD CONSTRAINT network_idempotency_tenant_id_lb_id_operation_id_operation_fkey FOREIGN KEY (tenant_id, lb_id, operation_id, operation_kind) REFERENCES public.network_operations(tenant_id, lb_id, operation_id, kind);

ALTER TABLE ONLY public.network_idempotency
    ADD CONSTRAINT network_idempotency_tenant_id_snat_id_fkey FOREIGN KEY (tenant_id, snat_id) REFERENCES public.network_snat_bindings(tenant_id, snat_id);

ALTER TABLE ONLY public.network_idempotency
    ADD CONSTRAINT network_idempotency_tenant_id_snat_id_operation_id_operati_fkey FOREIGN KEY (tenant_id, snat_id, operation_id, operation_kind) REFERENCES public.network_operations(tenant_id, snat_id, operation_id, kind);

ALTER TABLE ONLY public.network_idempotency
    ADD CONSTRAINT network_idempotency_tenant_id_subnet_id_operation_id_opera_fkey FOREIGN KEY (tenant_id, subnet_id, operation_id, operation_kind) REFERENCES public.network_operations(tenant_id, subnet_id, operation_id, kind);

ALTER TABLE ONLY public.network_idempotency
    ADD CONSTRAINT network_idempotency_tenant_id_vnic_id_fkey FOREIGN KEY (tenant_id, vnic_id) REFERENCES public.network_vnics(tenant_id, vnic_id);

ALTER TABLE ONLY public.network_idempotency
    ADD CONSTRAINT network_idempotency_tenant_id_vnic_id_operation_id_operati_fkey FOREIGN KEY (tenant_id, vnic_id, operation_id, operation_kind) REFERENCES public.network_operations(tenant_id, vnic_id, operation_id, kind);

ALTER TABLE ONLY public.network_idempotency
    ADD CONSTRAINT network_idempotency_tenant_id_vpc_id_operation_id_fkey FOREIGN KEY (tenant_id, vpc_id, operation_id) REFERENCES public.network_operations(tenant_id, vpc_id, operation_id);

ALTER TABLE ONLY public.network_idempotency
    ADD CONSTRAINT network_idempotency_tenant_id_vpc_id_operation_id_operatio_fkey FOREIGN KEY (tenant_id, vpc_id, operation_id, operation_kind) REFERENCES public.network_operations(tenant_id, vpc_id, operation_id, kind);

ALTER TABLE ONLY public.network_lb_components
    ADD CONSTRAINT network_lb_components_tenant_id_cluster_id_namespace_lb_i_fkey1 FOREIGN KEY (tenant_id, cluster_id, namespace, lb_id, member_id) REFERENCES public.network_lb_members(tenant_id, cluster_id, namespace, lb_id, member_id);

ALTER TABLE ONLY public.network_lb_components
    ADD CONSTRAINT network_lb_components_tenant_id_cluster_id_namespace_lb_i_fkey2 FOREIGN KEY (tenant_id, cluster_id, namespace, lb_id, target_version) REFERENCES public.network_lb_configurations(tenant_id, cluster_id, namespace, lb_id, config_version) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE ONLY public.network_lb_components
    ADD CONSTRAINT network_lb_components_tenant_id_cluster_id_namespace_lb_i_fkey3 FOREIGN KEY (tenant_id, cluster_id, namespace, lb_id, applied_config_version) REFERENCES public.network_lb_configurations(tenant_id, cluster_id, namespace, lb_id, config_version) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE ONLY public.network_lb_components
    ADD CONSTRAINT network_lb_components_tenant_id_cluster_id_namespace_lb_i_fkey4 FOREIGN KEY (tenant_id, cluster_id, namespace, lb_id, listener_id) REFERENCES public.network_lb_listeners(tenant_id, cluster_id, namespace, lb_id, listener_id);

ALTER TABLE ONLY public.network_lb_components
    ADD CONSTRAINT network_lb_components_tenant_id_cluster_id_namespace_lb_id_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, lb_id) REFERENCES public.network_load_balancers(tenant_id, cluster_id, namespace, lb_id);

ALTER TABLE ONLY public.network_lb_configuration_listeners
    ADD CONSTRAINT network_lb_configuration_lis_tenant_id_cluster_id_namespa_fkey1 FOREIGN KEY (tenant_id, cluster_id, namespace, lb_id, listener_id) REFERENCES public.network_lb_listeners(tenant_id, cluster_id, namespace, lb_id, listener_id);

ALTER TABLE ONLY public.network_lb_configuration_listeners
    ADD CONSTRAINT network_lb_configuration_list_tenant_id_cluster_id_namespa_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, lb_id, config_version) REFERENCES public.network_lb_configurations(tenant_id, cluster_id, namespace, lb_id, config_version);

ALTER TABLE ONLY public.network_lb_configuration_members
    ADD CONSTRAINT network_lb_configuration_mem_tenant_id_cluster_id_namespa_fkey1 FOREIGN KEY (tenant_id, cluster_id, namespace, lb_id, member_id) REFERENCES public.network_lb_members(tenant_id, cluster_id, namespace, lb_id, member_id);

ALTER TABLE ONLY public.network_lb_configuration_members
    ADD CONSTRAINT network_lb_configuration_memb_tenant_id_cluster_id_namespa_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, lb_id, config_version) REFERENCES public.network_lb_configurations(tenant_id, cluster_id, namespace, lb_id, config_version);

ALTER TABLE ONLY public.network_lb_configurations
    ADD CONSTRAINT network_lb_configurations_tenant_id_cluster_id_namespace_l_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, lb_id) REFERENCES public.network_load_balancers(tenant_id, cluster_id, namespace, lb_id);

ALTER TABLE ONLY public.network_lb_listener_members
    ADD CONSTRAINT network_lb_listener_members_tenant_id_lb_id_config_versio_fkey1 FOREIGN KEY (tenant_id, lb_id, config_version, member_id) REFERENCES public.network_lb_configuration_members(tenant_id, lb_id, config_version, member_id);

ALTER TABLE ONLY public.network_lb_listener_members
    ADD CONSTRAINT network_lb_listener_members_tenant_id_lb_id_config_version_fkey FOREIGN KEY (tenant_id, lb_id, config_version, listener_id) REFERENCES public.network_lb_configuration_listeners(tenant_id, lb_id, config_version, listener_id);

ALTER TABLE ONLY public.network_lb_listeners
    ADD CONSTRAINT network_lb_listeners_tenant_id_cluster_id_namespace_lb_id_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, lb_id) REFERENCES public.network_load_balancers(tenant_id, cluster_id, namespace, lb_id);

ALTER TABLE ONLY public.network_lb_members
    ADD CONSTRAINT network_lb_members_tenant_id_cluster_id_namespace_lb_id_vp_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, lb_id, vpc_id) REFERENCES public.network_load_balancers(tenant_id, cluster_id, namespace, lb_id, vpc_id);

ALTER TABLE ONLY public.network_lb_members
    ADD CONSTRAINT network_lb_members_tenant_id_cluster_id_namespace_vpc_id_s_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, vpc_id, subnet_id, attachment_id) REFERENCES public.network_attachments(tenant_id, cluster_id, namespace, vpc_id, subnet_id, attachment_id);

ALTER TABLE ONLY public.network_load_balancers
    ADD CONSTRAINT network_lb_provider_target_configuration FOREIGN KEY (tenant_id, cluster_id, namespace, lb_id, provider_target_version) REFERENCES public.network_lb_configurations(tenant_id, cluster_id, namespace, lb_id, config_version) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE ONLY public.network_lb_retired_bindings
    ADD CONSTRAINT network_lb_retired_bindings_tenant_id_cluster_id_namespac_fkey1 FOREIGN KEY (tenant_id, cluster_id, namespace, lb_id, cleanup_target_version) REFERENCES public.network_lb_configurations(tenant_id, cluster_id, namespace, lb_id, config_version);

ALTER TABLE ONLY public.network_lb_retired_bindings
    ADD CONSTRAINT network_lb_retired_bindings_tenant_id_cluster_id_namespace_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, lb_id) REFERENCES public.network_load_balancers(tenant_id, cluster_id, namespace, lb_id);

ALTER TABLE ONLY public.network_lb_retired_bindings
    ADD CONSTRAINT network_lb_retired_bindings_tenant_id_lb_id_operation_id_o_fkey FOREIGN KEY (tenant_id, lb_id, operation_id, operation_state) REFERENCES public.network_operations(tenant_id, lb_id, operation_id, state) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE ONLY public.network_lb_subnet_refs
    ADD CONSTRAINT network_lb_subnet_refs_tenant_id_cluster_id_namespace_lb_i_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, lb_id, vpc_id) REFERENCES public.network_load_balancers(tenant_id, cluster_id, namespace, lb_id, vpc_id);

ALTER TABLE ONLY public.network_lb_subnet_refs
    ADD CONSTRAINT network_lb_subnet_refs_tenant_id_cluster_id_namespace_subn_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, subnet_id) REFERENCES public.network_provider_bindings(tenant_id, cluster_id, namespace, subnet_id);

ALTER TABLE ONLY public.network_lb_subnet_refs
    ADD CONSTRAINT network_lb_subnet_refs_tenant_id_vpc_id_subnet_id_fkey FOREIGN KEY (tenant_id, vpc_id, subnet_id) REFERENCES public.network_subnets(tenant_id, vpc_id, subnet_id);

ALTER TABLE ONLY public.network_lb_vip_intents
    ADD CONSTRAINT network_lb_vip_intents_tenant_id_cluster_id_namespace_lb_i_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, lb_id, vpc_id, subnet_id, address) REFERENCES public.network_load_balancers(tenant_id, cluster_id, namespace, lb_id, vpc_id, subnet_id, private_ip);

ALTER TABLE ONLY public.network_legacy_device_retirement_idempotency
    ADD CONSTRAINT network_legacy_device_retirement__resource_id_operation_id_fkey FOREIGN KEY (resource_id, operation_id) REFERENCES public.network_legacy_device_retirements(resource_id, operation_id);

ALTER TABLE ONLY public.network_legacy_device_retirement_history
    ADD CONSTRAINT network_legacy_device_retirement_resource_id_operation_id_fkey1 FOREIGN KEY (resource_id, operation_id) REFERENCES public.network_legacy_device_retirements(resource_id, operation_id);

ALTER TABLE ONLY public.network_legacy_device_retirements
    ADD CONSTRAINT network_legacy_device_retirements_cluster_id_resource_id_fkey FOREIGN KEY (cluster_id, resource_id) REFERENCES public.network_device_adoptions(cluster_id, resource_id);

ALTER TABLE ONLY public.network_load_balancers
    ADD CONSTRAINT network_load_balancers_tenant_id_cluster_id_namespace_lb__fkey1 FOREIGN KEY (tenant_id, cluster_id, namespace, lb_id, applied_config_version) REFERENCES public.network_lb_configurations(tenant_id, cluster_id, namespace, lb_id, config_version) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE ONLY public.network_load_balancers
    ADD CONSTRAINT network_load_balancers_tenant_id_cluster_id_namespace_lb_i_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, lb_id, accepted_config_version) REFERENCES public.network_lb_configurations(tenant_id, cluster_id, namespace, lb_id, config_version) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE ONLY public.network_load_balancers
    ADD CONSTRAINT network_load_balancers_tenant_id_cluster_id_namespace_publ_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, public_eip_id, public_scope) REFERENCES public.network_eips(tenant_id, cluster_id, namespace, eip_id, scope);

ALTER TABLE ONLY public.network_load_balancers
    ADD CONSTRAINT network_load_balancers_tenant_id_cluster_id_namespace_subn_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, subnet_id) REFERENCES public.network_provider_bindings(tenant_id, cluster_id, namespace, subnet_id);

ALTER TABLE ONLY public.network_load_balancers
    ADD CONSTRAINT network_load_balancers_tenant_id_cluster_id_namespace_vpc__fkey FOREIGN KEY (tenant_id, cluster_id, namespace, vpc_id) REFERENCES public.network_provider_bindings(tenant_id, cluster_id, namespace, vpc_id);

ALTER TABLE ONLY public.network_load_balancers
    ADD CONSTRAINT network_load_balancers_tenant_id_lb_id_last_operation_id_fkey FOREIGN KEY (tenant_id, lb_id, last_operation_id) REFERENCES public.network_operations(tenant_id, lb_id, operation_id) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE ONLY public.network_load_balancers
    ADD CONSTRAINT network_load_balancers_tenant_id_vpc_id_subnet_id_fkey FOREIGN KEY (tenant_id, vpc_id, subnet_id) REFERENCES public.network_subnets(tenant_id, vpc_id, subnet_id);

ALTER TABLE ONLY public.network_operations
    ADD CONSTRAINT network_operations_subnet_fk FOREIGN KEY (tenant_id, subnet_id) REFERENCES public.network_subnets(tenant_id, subnet_id);

ALTER TABLE ONLY public.network_operations
    ADD CONSTRAINT network_operations_tenant_id_eip_id_fkey FOREIGN KEY (tenant_id, eip_id) REFERENCES public.network_eips(tenant_id, eip_id);

ALTER TABLE ONLY public.network_operations
    ADD CONSTRAINT network_operations_tenant_id_lb_id_fkey FOREIGN KEY (tenant_id, lb_id) REFERENCES public.network_load_balancers(tenant_id, lb_id);

ALTER TABLE ONLY public.network_operations
    ADD CONSTRAINT network_operations_tenant_id_snat_id_fkey FOREIGN KEY (tenant_id, snat_id) REFERENCES public.network_snat_bindings(tenant_id, snat_id);

ALTER TABLE ONLY public.network_operations
    ADD CONSTRAINT network_operations_tenant_id_vnic_id_fkey FOREIGN KEY (tenant_id, vnic_id) REFERENCES public.network_vnics(tenant_id, vnic_id);

ALTER TABLE ONLY public.network_operations
    ADD CONSTRAINT network_operations_tenant_id_vpc_id_fkey FOREIGN KEY (tenant_id, vpc_id) REFERENCES public.network_vpcs(tenant_id, vpc_id);

ALTER TABLE ONLY public.network_platform_history
    ADD CONSTRAINT network_platform_history_resource_id_fkey FOREIGN KEY (resource_id) REFERENCES public.network_platform_resources(resource_id);

ALTER TABLE ONLY public.network_platform_history
    ADD CONSTRAINT network_platform_history_resource_id_operation_id_fkey FOREIGN KEY (resource_id, operation_id) REFERENCES public.network_platform_operations(resource_id, operation_id);

ALTER TABLE ONLY public.network_platform_idempotency
    ADD CONSTRAINT network_platform_idempotency_cluster_id_resource_id_fkey FOREIGN KEY (cluster_id, resource_id) REFERENCES public.network_platform_resources(cluster_id, resource_id);

ALTER TABLE ONLY public.network_platform_idempotency
    ADD CONSTRAINT network_platform_idempotency_resource_id_operation_id_oper_fkey FOREIGN KEY (resource_id, operation_id, operation_kind) REFERENCES public.network_platform_operations(resource_id, operation_id, kind);

ALTER TABLE ONLY public.network_platform_network_observations
    ADD CONSTRAINT network_platform_network_observations_subnet_id_fkey FOREIGN KEY (subnet_id) REFERENCES public.network_platform_subnets(subnet_id);

ALTER TABLE ONLY public.network_platform_network_observations
    ADD CONSTRAINT network_platform_network_observations_vpc_id_fkey FOREIGN KEY (vpc_id) REFERENCES public.network_platform_vpcs(vpc_id);

ALTER TABLE ONLY public.network_platform_operations
    ADD CONSTRAINT network_platform_operations_resource_id_fkey FOREIGN KEY (resource_id) REFERENCES public.network_platform_resources(resource_id);

ALTER TABLE ONLY public.network_platform_reconciliations
    ADD CONSTRAINT network_platform_reconciliations_resource_id_fkey FOREIGN KEY (resource_id) REFERENCES public.network_platform_resources(resource_id);

ALTER TABLE ONLY public.network_platform_resources
    ADD CONSTRAINT network_platform_resources_resource_id_last_operation_id_fkey FOREIGN KEY (resource_id, last_operation_id) REFERENCES public.network_platform_operations(resource_id, operation_id) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE ONLY public.network_platform_subnets
    ADD CONSTRAINT network_platform_subnets_cluster_id_vpc_id_fkey FOREIGN KEY (cluster_id, vpc_id) REFERENCES public.network_platform_vpcs(cluster_id, vpc_id);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_tenant_id_cluster_id_namespace_fkey FOREIGN KEY (tenant_id, cluster_id, namespace) REFERENCES public.network_tenant_namespaces(tenant_id, cluster_id, namespace);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_tenant_id_cluster_id_namespace_l_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, lb_id) REFERENCES public.network_load_balancers(tenant_id, cluster_id, namespace, lb_id);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_tenant_id_eip_id_fkey FOREIGN KEY (tenant_id, eip_id) REFERENCES public.network_eips(tenant_id, eip_id);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_tenant_id_lb_id_fkey FOREIGN KEY (tenant_id, lb_id) REFERENCES public.network_load_balancers(tenant_id, lb_id);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_tenant_id_snat_id_fkey FOREIGN KEY (tenant_id, snat_id) REFERENCES public.network_snat_bindings(tenant_id, snat_id);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_tenant_id_subnet_id_fkey FOREIGN KEY (tenant_id, subnet_id) REFERENCES public.network_subnets(tenant_id, subnet_id);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_tenant_id_vnic_id_fkey FOREIGN KEY (tenant_id, vnic_id) REFERENCES public.network_vnics(tenant_id, vnic_id);

ALTER TABLE ONLY public.network_provider_bindings
    ADD CONSTRAINT network_provider_bindings_tenant_id_vpc_id_fkey FOREIGN KEY (tenant_id, vpc_id) REFERENCES public.network_vpcs(tenant_id, vpc_id);

ALTER TABLE ONLY public.network_public_pools
    ADD CONSTRAINT network_public_pools_cluster_id_gateway_id_fkey FOREIGN KEY (cluster_id, gateway_id) REFERENCES public.network_egress_gateways(cluster_id, resource_id);

ALTER TABLE ONLY public.network_public_pools
    ADD CONSTRAINT network_public_pools_cluster_id_resource_id_kind_fkey FOREIGN KEY (cluster_id, resource_id, kind) REFERENCES public.network_platform_resources(cluster_id, resource_id, kind);

ALTER TABLE ONLY public.network_public_pools
    ADD CONSTRAINT network_public_pools_cluster_id_vlan_network_id_fkey FOREIGN KEY (cluster_id, vlan_network_id) REFERENCES public.network_vlan_networks(cluster_id, resource_id);

ALTER TABLE ONLY public.network_reconciliations
    ADD CONSTRAINT network_reconciliations_tenant_id_eip_id_fkey FOREIGN KEY (tenant_id, eip_id) REFERENCES public.network_eips(tenant_id, eip_id);

ALTER TABLE ONLY public.network_reconciliations
    ADD CONSTRAINT network_reconciliations_tenant_id_lb_id_fkey FOREIGN KEY (tenant_id, lb_id) REFERENCES public.network_load_balancers(tenant_id, lb_id);

ALTER TABLE ONLY public.network_reconciliations
    ADD CONSTRAINT network_reconciliations_tenant_id_snat_id_fkey FOREIGN KEY (tenant_id, snat_id) REFERENCES public.network_snat_bindings(tenant_id, snat_id);

ALTER TABLE ONLY public.network_reconciliations
    ADD CONSTRAINT network_reconciliations_tenant_id_subnet_id_fkey FOREIGN KEY (tenant_id, subnet_id) REFERENCES public.network_subnets(tenant_id, subnet_id);

ALTER TABLE ONLY public.network_reconciliations
    ADD CONSTRAINT network_reconciliations_tenant_id_vnic_id_fkey FOREIGN KEY (tenant_id, vnic_id) REFERENCES public.network_vnics(tenant_id, vnic_id);

ALTER TABLE ONLY public.network_reconciliations
    ADD CONSTRAINT network_reconciliations_tenant_id_vpc_id_fkey FOREIGN KEY (tenant_id, vpc_id) REFERENCES public.network_vpcs(tenant_id, vpc_id);

ALTER TABLE ONLY public.network_resource_history
    ADD CONSTRAINT network_resource_history_tenant_id_eip_id_fkey FOREIGN KEY (tenant_id, eip_id) REFERENCES public.network_eips(tenant_id, eip_id);

ALTER TABLE ONLY public.network_resource_history
    ADD CONSTRAINT network_resource_history_tenant_id_eip_id_operation_id_fkey FOREIGN KEY (tenant_id, eip_id, operation_id) REFERENCES public.network_operations(tenant_id, eip_id, operation_id);

ALTER TABLE ONLY public.network_resource_history
    ADD CONSTRAINT network_resource_history_tenant_id_lb_id_fkey FOREIGN KEY (tenant_id, lb_id) REFERENCES public.network_load_balancers(tenant_id, lb_id);

ALTER TABLE ONLY public.network_resource_history
    ADD CONSTRAINT network_resource_history_tenant_id_lb_id_operation_id_fkey FOREIGN KEY (tenant_id, lb_id, operation_id) REFERENCES public.network_operations(tenant_id, lb_id, operation_id);

ALTER TABLE ONLY public.network_resource_history
    ADD CONSTRAINT network_resource_history_tenant_id_snat_id_fkey FOREIGN KEY (tenant_id, snat_id) REFERENCES public.network_snat_bindings(tenant_id, snat_id);

ALTER TABLE ONLY public.network_resource_history
    ADD CONSTRAINT network_resource_history_tenant_id_snat_id_operation_id_fkey FOREIGN KEY (tenant_id, snat_id, operation_id) REFERENCES public.network_operations(tenant_id, snat_id, operation_id);

ALTER TABLE ONLY public.network_resource_history
    ADD CONSTRAINT network_resource_history_tenant_id_subnet_id_fkey FOREIGN KEY (tenant_id, subnet_id) REFERENCES public.network_subnets(tenant_id, subnet_id);

ALTER TABLE ONLY public.network_resource_history
    ADD CONSTRAINT network_resource_history_tenant_id_subnet_id_operation_id_fkey FOREIGN KEY (tenant_id, subnet_id, operation_id) REFERENCES public.network_operations(tenant_id, subnet_id, operation_id);

ALTER TABLE ONLY public.network_resource_history
    ADD CONSTRAINT network_resource_history_tenant_id_vnic_id_fkey FOREIGN KEY (tenant_id, vnic_id) REFERENCES public.network_vnics(tenant_id, vnic_id);

ALTER TABLE ONLY public.network_resource_history
    ADD CONSTRAINT network_resource_history_tenant_id_vnic_id_operation_id_fkey FOREIGN KEY (tenant_id, vnic_id, operation_id) REFERENCES public.network_operations(tenant_id, vnic_id, operation_id);

ALTER TABLE ONLY public.network_resource_history
    ADD CONSTRAINT network_resource_history_tenant_id_vpc_id_fkey FOREIGN KEY (tenant_id, vpc_id) REFERENCES public.network_vpcs(tenant_id, vpc_id);

ALTER TABLE ONLY public.network_resource_history
    ADD CONSTRAINT network_resource_history_tenant_id_vpc_id_operation_id_fkey FOREIGN KEY (tenant_id, vpc_id, operation_id) REFERENCES public.network_operations(tenant_id, vpc_id, operation_id);

ALTER TABLE ONLY public.network_security_group_references
    ADD CONSTRAINT network_security_group_refere_tenant_id_target_type_target_fkey FOREIGN KEY (tenant_id, target_type, target_id) REFERENCES public.network_security_group_targets(tenant_id, target_type, target_id);

ALTER TABLE ONLY public.network_security_group_references
    ADD CONSTRAINT network_security_group_referen_tenant_id_security_group_id_fkey FOREIGN KEY (tenant_id, security_group_id) REFERENCES public.network_security_groups(tenant_id, security_group_id);

ALTER TABLE ONLY public.network_snat_bindings
    ADD CONSTRAINT network_snat_bindings_tenant_id_cluster_id_namespace_eip__fkey1 FOREIGN KEY (tenant_id, cluster_id, namespace, eip_id, purpose) REFERENCES public.network_eips(tenant_id, cluster_id, namespace, eip_id, scope);

ALTER TABLE ONLY public.network_snat_bindings
    ADD CONSTRAINT network_snat_bindings_tenant_id_cluster_id_namespace_eip__fkey2 FOREIGN KEY (tenant_id, cluster_id, namespace, eip_id, system_owner_vpc) REFERENCES public.network_eips(tenant_id, cluster_id, namespace, eip_id, system_owner_vpc);

ALTER TABLE ONLY public.network_snat_bindings
    ADD CONSTRAINT network_snat_bindings_tenant_id_cluster_id_namespace_eip_i_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, eip_id) REFERENCES public.network_eips(tenant_id, cluster_id, namespace, eip_id);

ALTER TABLE ONLY public.network_snat_bindings
    ADD CONSTRAINT network_snat_bindings_tenant_id_cluster_id_namespace_fkey FOREIGN KEY (tenant_id, cluster_id, namespace) REFERENCES public.network_tenant_namespaces(tenant_id, cluster_id, namespace);

ALTER TABLE ONLY public.network_snat_bindings
    ADD CONSTRAINT network_snat_bindings_tenant_id_cluster_id_namespace_vpc_i_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, vpc_id) REFERENCES public.network_provider_bindings(tenant_id, cluster_id, namespace, vpc_id);

ALTER TABLE ONLY public.network_snat_bindings
    ADD CONSTRAINT network_snat_bindings_tenant_id_snat_id_last_operation_id_fkey FOREIGN KEY (tenant_id, snat_id, last_operation_id) REFERENCES public.network_operations(tenant_id, snat_id, operation_id) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE ONLY public.network_snat_bindings
    ADD CONSTRAINT network_snat_bindings_tenant_id_vpc_id_fkey FOREIGN KEY (tenant_id, vpc_id) REFERENCES public.network_vpcs(tenant_id, vpc_id);

ALTER TABLE ONLY public.network_subnets
    ADD CONSTRAINT network_subnets_last_operation FOREIGN KEY (tenant_id, subnet_id, last_operation_id) REFERENCES public.network_operations(tenant_id, subnet_id, operation_id) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE ONLY public.network_subnets
    ADD CONSTRAINT network_subnets_tenant_id_vpc_id_fkey FOREIGN KEY (tenant_id, vpc_id) REFERENCES public.network_vpcs(tenant_id, vpc_id);

ALTER TABLE ONLY public.network_virtual_switch_history
    ADD CONSTRAINT network_virtual_switch_history_resource_id_fkey FOREIGN KEY (resource_id) REFERENCES public.network_virtual_switches(resource_id);

ALTER TABLE ONLY public.network_virtual_switch_history
    ADD CONSTRAINT network_virtual_switch_history_resource_id_operation_id_fkey FOREIGN KEY (resource_id, operation_id) REFERENCES public.network_virtual_switch_operations(resource_id, operation_id);

ALTER TABLE ONLY public.network_virtual_switch_idempotency
    ADD CONSTRAINT network_virtual_switch_idempotenc_resource_id_operation_id_fkey FOREIGN KEY (resource_id, operation_id) REFERENCES public.network_virtual_switch_operations(resource_id, operation_id);

ALTER TABLE ONLY public.network_virtual_switch_operations
    ADD CONSTRAINT network_virtual_switch_operations_resource_id_fkey FOREIGN KEY (resource_id) REFERENCES public.network_virtual_switches(resource_id);

ALTER TABLE ONLY public.network_virtual_switch_reconciliations
    ADD CONSTRAINT network_virtual_switch_reconciliations_resource_id_fkey FOREIGN KEY (resource_id) REFERENCES public.network_virtual_switches(resource_id);

ALTER TABLE ONLY public.network_virtual_switches
    ADD CONSTRAINT network_virtual_switches_resource_id_last_operation_id_fkey FOREIGN KEY (resource_id, last_operation_id) REFERENCES public.network_virtual_switch_operations(resource_id, operation_id) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE ONLY public.network_vlan_networks
    ADD CONSTRAINT network_vlan_networks_cluster_id_device_id_fkey FOREIGN KEY (cluster_id, device_id) REFERENCES public.network_device_adoptions(cluster_id, resource_id);

ALTER TABLE ONLY public.network_vlan_networks
    ADD CONSTRAINT network_vlan_networks_cluster_id_resource_id_kind_fkey FOREIGN KEY (cluster_id, resource_id, kind) REFERENCES public.network_platform_resources(cluster_id, resource_id, kind);

ALTER TABLE ONLY public.network_vlan_networks
    ADD CONSTRAINT network_vlan_networks_virtual_switch_id_cluster_id_fkey FOREIGN KEY (virtual_switch_id, cluster_id) REFERENCES public.network_virtual_switches(resource_id, cluster_id);

ALTER TABLE ONLY public.network_vm_namespaces
    ADD CONSTRAINT network_vm_namespaces_tenant_id_cluster_id_namespace_fkey FOREIGN KEY (tenant_id, cluster_id, namespace) REFERENCES public.network_tenant_namespaces(tenant_id, cluster_id, namespace);

ALTER TABLE ONLY public.network_vnic_bindings
    ADD CONSTRAINT network_vnic_bindings_tenant_id_vnic_id_fkey FOREIGN KEY (tenant_id, vnic_id) REFERENCES public.network_vnics(tenant_id, vnic_id);

ALTER TABLE ONLY public.network_vnics
    ADD CONSTRAINT network_vnics_platform_vpc_id_platform_subnet_id_fkey FOREIGN KEY (platform_vpc_id, platform_subnet_id) REFERENCES public.network_platform_subnets(vpc_id, subnet_id);

ALTER TABLE ONLY public.network_vnics
    ADD CONSTRAINT network_vnics_tenant_id_vnic_id_last_operation_id_fkey FOREIGN KEY (tenant_id, vnic_id, last_operation_id) REFERENCES public.network_operations(tenant_id, vnic_id, operation_id) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE ONLY public.network_vnics
    ADD CONSTRAINT network_vnics_tenant_id_vpc_id_subnet_id_fkey FOREIGN KEY (tenant_id, vpc_id, subnet_id) REFERENCES public.network_subnets(tenant_id, vpc_id, subnet_id);

ALTER TABLE ONLY public.network_vpc_base_connectivity
    ADD CONSTRAINT network_vpc_base_connectivit_tenant_id_cluster_id_namespa_fkey1 FOREIGN KEY (tenant_id, cluster_id, namespace, eip_id, vpc_id) REFERENCES public.network_eips(tenant_id, cluster_id, namespace, eip_id, system_owner_vpc);

ALTER TABLE ONLY public.network_vpc_base_connectivity
    ADD CONSTRAINT network_vpc_base_connectivit_tenant_id_cluster_id_namespa_fkey2 FOREIGN KEY (tenant_id, cluster_id, namespace, snat_id, vpc_id, eip_id, purpose) REFERENCES public.network_snat_bindings(tenant_id, cluster_id, namespace, snat_id, vpc_id, eip_id, purpose);

ALTER TABLE ONLY public.network_vpc_base_connectivity
    ADD CONSTRAINT network_vpc_base_connectivity_cluster_id_pool_id_pool_revi_fkey FOREIGN KEY (cluster_id, pool_id, pool_revision, purpose) REFERENCES public.network_public_pools(cluster_id, resource_id, config_revision, scope);

ALTER TABLE ONLY public.network_vpc_base_connectivity
    ADD CONSTRAINT network_vpc_base_connectivity_tenant_id_cluster_id_namespa_fkey FOREIGN KEY (tenant_id, cluster_id, namespace, vpc_id) REFERENCES public.network_provider_bindings(tenant_id, cluster_id, namespace, vpc_id);

ALTER TABLE ONLY public.network_vpc_base_connectivity
    ADD CONSTRAINT network_vpc_base_connectivity_tenant_id_vpc_id_operation_i_fkey FOREIGN KEY (tenant_id, vpc_id, operation_id) REFERENCES public.network_operations(tenant_id, vpc_id, operation_id);

ALTER TABLE ONLY public.network_vpcs
    ADD CONSTRAINT network_vpcs_last_operation FOREIGN KEY (tenant_id, vpc_id, last_operation_id) REFERENCES public.network_operations(tenant_id, vpc_id, operation_id) DEFERRABLE INITIALLY DEFERRED;
