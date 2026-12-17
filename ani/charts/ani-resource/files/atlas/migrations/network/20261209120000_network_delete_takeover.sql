-- Network delete takeover: one persisted native-call fact per managed row.
--
-- The column is nullable by design: NULL means "no unresolved native call"
-- for a new lifecycle, while pure legacy DELETE/stable rows keep their old
-- pending fields without inventing a call. Historical facts that cannot be
-- resolved automatically are marked legacy_unknown / legacy_conditional.

ALTER TABLE network_provider_bindings ADD COLUMN provider_call jsonb;
ALTER TABLE network_platform_resources ADD COLUMN provider_call jsonb;
ALTER TABLE network_default_vpc_egresses ADD COLUMN provider_call jsonb;
ALTER TABLE network_security_groups ADD COLUMN provider_call jsonb;
ALTER TABLE network_security_group_targets ADD COLUMN provider_call jsonb;
ALTER TABLE network_lb_components ADD COLUMN provider_call jsonb;

ALTER TABLE network_provider_bindings ADD CONSTRAINT network_provider_bindings_provider_call_check CHECK (provider_call IS NULL OR jsonb_typeof(provider_call) = 'object');
ALTER TABLE network_platform_resources ADD CONSTRAINT network_platform_resources_provider_call_check CHECK (provider_call IS NULL OR jsonb_typeof(provider_call) = 'object');
ALTER TABLE network_default_vpc_egresses ADD CONSTRAINT network_default_vpc_egresses_provider_call_check CHECK (provider_call IS NULL OR jsonb_typeof(provider_call) = 'object');
ALTER TABLE network_security_groups ADD CONSTRAINT network_security_groups_provider_call_check CHECK (provider_call IS NULL OR jsonb_typeof(provider_call) = 'object');
ALTER TABLE network_security_group_targets ADD CONSTRAINT network_security_group_targets_provider_call_check CHECK (provider_call IS NULL OR jsonb_typeof(provider_call) = 'object');
ALTER TABLE network_lb_components ADD CONSTRAINT network_lb_components_provider_call_check CHECK (provider_call IS NULL OR jsonb_typeof(provider_call) = 'object');

-- ---------------------------------------------------------------------------
-- M2.2 provider bindings
-- ---------------------------------------------------------------------------

-- A manual RequestedIP VNic update may have dispatched a child VNicIP POST
-- before the parent annotation PATCH. The old flow cannot prove that child
-- create ended, so keep it in the explicit unknown-create boundary.
UPDATE network_provider_bindings b
SET provider_call = jsonb_build_object('id', gen_random_uuid()::text, 'state', 'legacy_unknown')
FROM network_vnics v
WHERE v.tenant_id = b.tenant_id AND v.vnic_id = b.vnic_id
  AND v.state <> 'deleted'
  AND b.provider_call IS NULL
  AND v.owner_vm_id IS NULL
  AND v.requested_ip <> ''
  AND b.pending_action = 'update';

-- Unknown CREATE on an active parent: the old Create may still be retried by
-- the drained client or may only be observable after the process exited.
UPDATE network_provider_bindings b
SET provider_call = jsonb_build_object('id', gen_random_uuid()::text, 'state', 'legacy_unknown')
WHERE b.provider_call IS NULL
  AND (b.pending_action = 'create' OR (b.create_dispatched AND b.provider_uid = ''))
  AND (
    (b.vpc_id IS NOT NULL AND EXISTS (SELECT 1 FROM network_vpcs t WHERE t.tenant_id=b.tenant_id AND t.vpc_id=b.vpc_id AND t.state<>'deleted'))
    OR (b.subnet_id IS NOT NULL AND EXISTS (SELECT 1 FROM network_subnets t WHERE t.tenant_id=b.tenant_id AND t.subnet_id=b.subnet_id AND t.state<>'deleted'))
    OR (b.eip_id IS NOT NULL AND EXISTS (SELECT 1 FROM network_eips t WHERE t.tenant_id=b.tenant_id AND t.eip_id=b.eip_id AND t.state<>'deleted'))
    OR (b.snat_id IS NOT NULL AND EXISTS (SELECT 1 FROM network_snat_bindings t WHERE t.tenant_id=b.tenant_id AND t.snat_id=b.snat_id AND t.state<>'deleted'))
    OR (b.vnic_id IS NOT NULL AND EXISTS (SELECT 1 FROM network_vnics t WHERE t.tenant_id=b.tenant_id AND t.vnic_id=b.vnic_id AND t.state<>'deleted'))
    OR (b.vnic_eip_id IS NOT NULL AND EXISTS (SELECT 1 FROM network_vnic_eip_bindings t WHERE t.tenant_id=b.tenant_id AND t.vnic_eip_id=b.vnic_eip_id AND t.state<>'deleted'))
    OR (b.lb_id IS NOT NULL AND EXISTS (SELECT 1 FROM network_load_balancers t WHERE t.tenant_id=b.tenant_id AND t.lb_id=b.lb_id AND t.state<>'deleted'))
  );

-- Pure conditional PATCH: the object still exists with a known UID. The old
-- request's UID/RV condition is fixed when the new worker prepares the fence.
UPDATE network_provider_bindings b
SET provider_call = jsonb_build_object(
  'id', gen_random_uuid()::text,
  'state', 'legacy_conditional',
  'action', 'update',
  'binding_id', b.binding_id,
  'target', jsonb_build_object(
    'cluster_id', b.cluster_id,
    'api_version', CASE b.resource_kind WHEN 'load_balancer' THEN 'gateway.networking.k8s.io/v1' ELSE 'networking.kubercloud.com/v1' END,
    'kind', CASE b.resource_kind
      WHEN 'vpc' THEN 'VPC' WHEN 'subnet' THEN 'Subnet' WHEN 'vnic' THEN 'VNic'
      WHEN 'eip' THEN 'EIP' WHEN 'snat' THEN 'Snat' WHEN 'vnic_eip' THEN 'Nat'
      WHEN 'load_balancer' THEN 'Gateway' ELSE '' END,
    'resource', CASE b.resource_kind
      WHEN 'vpc' THEN 'vpcs' WHEN 'subnet' THEN 'subnets' WHEN 'vnic' THEN 'vnics'
      WHEN 'eip' THEN 'eips' WHEN 'snat' THEN 'snats' WHEN 'vnic_eip' THEN 'nats'
      WHEN 'load_balancer' THEN 'gateways' ELSE '' END,
    'namespace', b.namespace,
    'name', b.provider_name),
  'expected_uid', b.provider_uid)
WHERE b.provider_call IS NULL
  AND b.pending_action = 'update'
  AND b.provider_uid <> ''
  AND (
    (b.vpc_id IS NOT NULL AND EXISTS (SELECT 1 FROM network_vpcs t WHERE t.tenant_id=b.tenant_id AND t.vpc_id=b.vpc_id AND t.state<>'deleted'))
    OR (b.subnet_id IS NOT NULL AND EXISTS (SELECT 1 FROM network_subnets t WHERE t.tenant_id=b.tenant_id AND t.subnet_id=b.subnet_id AND t.state<>'deleted'))
    OR (b.eip_id IS NOT NULL AND EXISTS (SELECT 1 FROM network_eips t WHERE t.tenant_id=b.tenant_id AND t.eip_id=b.eip_id AND t.state<>'deleted'))
    OR (b.snat_id IS NOT NULL AND EXISTS (SELECT 1 FROM network_snat_bindings t WHERE t.tenant_id=b.tenant_id AND t.snat_id=b.snat_id AND t.state<>'deleted'))
    OR (b.vnic_id IS NOT NULL AND EXISTS (SELECT 1 FROM network_vnics t WHERE t.tenant_id=b.tenant_id AND t.vnic_id=b.vnic_id AND t.state<>'deleted'))
    OR (b.vnic_eip_id IS NOT NULL AND EXISTS (SELECT 1 FROM network_vnic_eip_bindings t WHERE t.tenant_id=b.tenant_id AND t.vnic_eip_id=b.vnic_eip_id AND t.state<>'deleted'))
    OR (b.lb_id IS NOT NULL AND EXISTS (SELECT 1 FROM network_load_balancers t WHERE t.tenant_id=b.tenant_id AND t.lb_id=b.lb_id AND t.state<>'deleted'))
  );

-- ---------------------------------------------------------------------------
-- M2.2 platform resources
-- ---------------------------------------------------------------------------
UPDATE network_platform_resources p
SET provider_call = jsonb_build_object('id', gen_random_uuid()::text, 'state', 'legacy_unknown')
WHERE p.provider_call IS NULL
  AND p.state <> 'deleted'
  AND p.kind IN ('vlan', 'egress_gateway', 'public_pool')
  AND (p.pending_action = 'create' OR (p.create_dispatched AND p.provider_uid = ''));

INSERT INTO network_platform_reconciliations (resource_id, next_run_at)
SELECT p.resource_id, clock_timestamp()
FROM network_platform_resources p
WHERE p.provider_call IS NOT NULL
ON CONFLICT (resource_id) DO UPDATE
SET next_run_at = clock_timestamp(),
    lease_owner = NULL,
    lease_until = NULL,
    lease_epoch = network_platform_reconciliations.lease_epoch + 1;

-- ---------------------------------------------------------------------------
-- M2.2 LB components
-- ---------------------------------------------------------------------------
UPDATE network_lb_components c
SET provider_call = jsonb_build_object('id', gen_random_uuid()::text, 'state', 'legacy_unknown')
WHERE c.provider_call IS NULL
  AND c.deleted_at IS NULL
  AND (c.pending_action = 'create' OR (c.create_dispatched AND c.provider_uid = ''));

UPDATE network_lb_components c
SET provider_call = jsonb_build_object(
  'id', gen_random_uuid()::text,
  'state', 'legacy_conditional',
  'action', 'update',
  'binding_id', c.component_id,
  'target', jsonb_build_object(
    'cluster_id', c.cluster_id,
    'api_version', CASE c.kind
      WHEN 'route' THEN 'gateway.networking.k8s.io/v1'
      WHEN 'tcp_route' THEN 'gateway.networking.k8s.io/v1alpha2'
      WHEN 'udp_route' THEN 'gateway.networking.k8s.io/v1alpha2'
      ELSE 'gateway.envoyproxy.io/v1alpha1' END,
    'kind', CASE c.kind
      WHEN 'envoy_proxy' THEN 'EnvoyProxy' WHEN 'route' THEN 'HTTPRoute'
      WHEN 'tcp_route' THEN 'TCPRoute' WHEN 'udp_route' THEN 'UDPRoute'
      WHEN 'policy' THEN 'BackendTrafficPolicy' WHEN 'client_policy' THEN 'ClientTrafficPolicy'
      WHEN 'patch_policy' THEN 'EnvoyPatchPolicy' WHEN 'backend' THEN 'Backend' ELSE '' END,
    'resource', CASE c.kind
      WHEN 'envoy_proxy' THEN 'envoyproxies' WHEN 'route' THEN 'httproutes'
      WHEN 'tcp_route' THEN 'tcproutes' WHEN 'udp_route' THEN 'udproutes'
      WHEN 'policy' THEN 'backendtrafficpolicies' WHEN 'client_policy' THEN 'clienttrafficpolicies'
      WHEN 'patch_policy' THEN 'envoypatchpolicies' WHEN 'backend' THEN 'backends' ELSE '' END,
    'namespace', c.namespace,
    'name', c.provider_name),
  'expected_uid', c.provider_uid)
WHERE c.provider_call IS NULL
  AND c.deleted_at IS NULL
  AND c.pending_action = 'update'
  AND c.provider_uid <> '';

INSERT INTO network_reconciliations (tenant_id, lb_id, next_run_at)
SELECT c.tenant_id, c.lb_id, clock_timestamp()
FROM network_lb_components c
WHERE c.provider_call IS NOT NULL
GROUP BY c.tenant_id, c.lb_id
ON CONFLICT (tenant_id, lb_id) DO UPDATE
SET next_run_at = clock_timestamp(),
    lease_owner = NULL,
    lease_until = NULL,
    lease_epoch = network_reconciliations.lease_epoch + 1;

INSERT INTO network_reconciliations (tenant_id, vpc_id, subnet_id, eip_id, snat_id, lb_id, vnic_id, vnic_eip_id, next_run_at)
SELECT b.tenant_id, b.vpc_id, b.subnet_id, b.eip_id, b.snat_id, b.lb_id, b.vnic_id, b.vnic_eip_id, clock_timestamp()
FROM network_provider_bindings b
WHERE b.provider_call IS NOT NULL
ON CONFLICT DO NOTHING;

UPDATE network_reconciliations r
SET next_run_at = clock_timestamp(),
    lease_owner = NULL,
    lease_until = NULL,
    lease_epoch = r.lease_epoch + 1
WHERE EXISTS (
  SELECT 1 FROM network_provider_bindings b
  WHERE b.provider_call IS NOT NULL
    AND b.tenant_id = r.tenant_id
    AND coalesce(b.vpc_id, b.subnet_id, b.eip_id, b.snat_id, b.lb_id, b.vnic_id, b.vnic_eip_id)
      = coalesce(r.vpc_id, r.subnet_id, r.eip_id, r.snat_id, r.lb_id, r.vnic_id, r.vnic_eip_id)
);

-- ---------------------------------------------------------------------------
-- M2.2 default VPC egress: create stages only; a known-UID delete stays NULL.
-- ---------------------------------------------------------------------------
UPDATE network_default_vpc_egresses e
SET provider_call = jsonb_build_object('id', gen_random_uuid()::text, 'state', 'legacy_unknown')
WHERE e.provider_call IS NULL
  AND e.retired_at IS NULL
  AND e.pending_action IN ('create_eip', 'create_snat');

UPDATE network_default_vpc_egresses e
SET next_run_at = clock_timestamp(),
    lease_owner = NULL,
    lease_until = NULL,
    lease_epoch = e.lease_epoch + 1
WHERE e.provider_call IS NOT NULL;

-- ---------------------------------------------------------------------------
-- M2.2 security groups and direct EIP/VNic targets
-- ---------------------------------------------------------------------------
UPDATE network_security_groups g
SET provider_call = jsonb_build_object('id', gen_random_uuid()::text, 'state', 'legacy_unknown')
WHERE g.provider_call IS NULL
  AND g.state <> 'deleted'
  AND coalesce(g.payload->>'ProviderUID', '') = ''
  AND EXISTS (
    SELECT 1 FROM network_security_group_operations o
    WHERE o.tenant_id = g.tenant_id
      AND o.payload->>'ResourceID' = g.security_group_id
      AND o.payload->>'Kind' LIKE 'create_%'
      AND (
        -- Current create still owns the accepted operation.
        (o.operation_id::text = g.payload->>'LastOperationID' AND o.payload->>'CompletedAt' IS NULL)
        -- A superseded create no longer owns LastOperationID, but its native
        -- POST may still have reached the provider. Terminal operation state
        -- alone cannot prove the native call ended.
        OR (o.payload->>'State' = 'failed' AND o.payload->>'Reason' = 'OPERATION_SUPERSEDED')
      )
  );

UPDATE network_security_groups g
SET provider_call = jsonb_build_object(
  'id', gen_random_uuid()::text,
  'state', 'legacy_conditional',
  'action', 'update',
  'binding_id', coalesce(g.payload->>'BindingID', ''),
  'target', jsonb_build_object(
    'cluster_id', coalesce(g.payload->>'ClusterID', ''),
    'api_version', 'networking.kubercloud.com/v1',
    'kind', 'SecurityGroup',
    'resource', 'securitygroups',
    'namespace', coalesce(g.payload->>'Namespace', ''),
    'name', coalesce(g.payload->>'ProviderName', '')),
  'expected_uid', g.payload->>'ProviderUID')
WHERE g.provider_call IS NULL
  AND g.state <> 'deleted'
  AND coalesce(g.payload->>'ProviderUID', '') <> ''
  AND (
    EXISTS (
      SELECT 1 FROM network_security_group_operations o
      WHERE o.tenant_id = g.tenant_id
        AND o.payload->>'Kind' = 'update_security_group'
        AND o.payload->>'CompletedAt' IS NULL
        AND o.payload->>'ResourceID' = g.security_group_id
    )
    OR (
      EXISTS (
        SELECT 1 FROM network_security_group_reconciliations r
        WHERE r.tenant_id = g.tenant_id AND r.target_type = 'security_group'
          AND r.target_id = g.security_group_id AND r.next_run_at <> 'infinity'::timestamptz
      )
      -- A pending delete task is not evidence of an unclosed conditional PATCH.
      AND NOT EXISTS (
        SELECT 1 FROM network_security_group_operations o
        WHERE o.tenant_id = g.tenant_id
          AND o.operation_id::text = g.payload->>'LastOperationID'
          AND o.payload->>'Kind' LIKE 'delete_%'
      )
    )
  );

UPDATE network_security_group_targets t
SET provider_call = jsonb_build_object(
  'id', gen_random_uuid()::text,
  'state', 'legacy_conditional',
  'action', 'update',
  'binding_id', b.binding_id,
  'target', jsonb_build_object(
    'cluster_id', b.cluster_id,
    'api_version', 'networking.kubercloud.com/v1',
    'kind', CASE t.target_type WHEN 'eip' THEN 'EIP' ELSE 'VNic' END,
    'resource', CASE t.target_type WHEN 'eip' THEN 'eips' ELSE 'vnics' END,
    'namespace', b.namespace,
    'name', b.provider_name),
  'expected_uid', b.provider_uid)
FROM network_provider_bindings b
WHERE t.provider_call IS NULL
  AND t.target_type IN ('eip', 'vnic')
  AND t.payload->>'State' = 'applying'
  AND b.tenant_id = t.tenant_id
  AND b.resource_kind = t.target_type
  AND ((t.target_type = 'eip' AND b.eip_id = t.target_id) OR (t.target_type = 'vnic' AND b.vnic_id = t.target_id));

INSERT INTO network_security_group_reconciliations (tenant_id, target_type, target_id, requested_version, next_run_at)
SELECT t.tenant_id, t.target_type, t.target_id, t.version, clock_timestamp()
FROM network_security_group_targets t
WHERE t.provider_call IS NOT NULL
ON CONFLICT (tenant_id, target_type, target_id) DO UPDATE
SET requested_version = excluded.requested_version,
    requested_generation = network_security_group_reconciliations.requested_generation + 1,
    lease_owner = NULL,
    lease_until = NULL,
    lease_epoch = network_security_group_reconciliations.lease_epoch + 1,
    next_run_at = clock_timestamp();

INSERT INTO network_security_group_reconciliations (tenant_id, target_type, target_id, requested_version, next_run_at)
SELECT g.tenant_id, 'security_group', g.security_group_id, g.version, clock_timestamp()
FROM network_security_groups g
WHERE g.provider_call IS NOT NULL
ON CONFLICT (tenant_id, target_type, target_id) DO UPDATE
SET requested_version = excluded.requested_version,
    requested_generation = network_security_group_reconciliations.requested_generation + 1,
    lease_owner = NULL,
    lease_until = NULL,
    lease_epoch = network_security_group_reconciliations.lease_epoch + 1,
    next_run_at = clock_timestamp();

-- ---------------------------------------------------------------------------
-- M2.3 resolved legacy receipts must wait for their fact.
-- ---------------------------------------------------------------------------
UPDATE network_idempotency r
SET terminal_at = NULL, expires_at = NULL
WHERE r.retention_policy = 'TERMINAL_24H'
  AND r.terminal_at IS NOT NULL
  AND EXISTS (
    SELECT 1 FROM network_provider_bindings b
    WHERE b.provider_call IS NOT NULL
      AND b.tenant_id = r.tenant_id
      AND coalesce(b.vpc_id, b.subnet_id, b.eip_id, b.snat_id, b.lb_id, b.vnic_id) = coalesce(r.vpc_id, r.subnet_id, r.eip_id, r.snat_id, r.lb_id, r.vnic_id)
  );

UPDATE network_security_group_idempotency r
SET terminal_at = NULL, expires_at = NULL
WHERE r.retention_policy = 'TERMINAL_24H'
  AND r.terminal_at IS NOT NULL
  AND EXISTS (
    SELECT 1
    FROM network_security_group_operations o
    JOIN network_security_groups g
      ON g.tenant_id = o.tenant_id AND g.security_group_id = o.payload->>'ResourceID'
    WHERE o.tenant_id = r.tenant_id AND o.operation_id = r.operation_id
      AND g.provider_call IS NOT NULL
  );

-- EIP security-group receipts are keyed by the EIP's set_eip_security_groups
-- operation, while the legacy condition lives on the direct EIP target.
UPDATE network_security_group_idempotency r
SET terminal_at = NULL, expires_at = NULL
WHERE r.retention_policy = 'TERMINAL_24H'
  AND r.terminal_at IS NOT NULL
  AND EXISTS (
    SELECT 1
    FROM network_security_group_operations o
    JOIN network_security_group_targets t
      ON t.tenant_id = o.tenant_id AND t.target_type = 'eip'
     AND t.target_id = o.payload->>'ResourceID'
    WHERE o.tenant_id = r.tenant_id AND o.operation_id = r.operation_id
      AND o.payload->>'Kind' = 'set_eip_security_groups'
      AND t.provider_call IS NOT NULL
  );
