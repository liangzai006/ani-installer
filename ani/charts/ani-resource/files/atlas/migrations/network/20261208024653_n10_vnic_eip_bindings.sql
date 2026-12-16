-- Source: migrations/0043_vnic_eip_bindings.sql.

-- Persisted EIP-vNIC binding product resource. The native Nat identity stays in
-- network_provider_bindings; VPC/Subnet references are read from the VNIC.
CREATE TABLE network_vnic_eip_bindings (
 tenant_id uuid NOT NULL,
 vnic_eip_id text NOT NULL CHECK (vnic_eip_id ~ '^veip_[0-9a-f]{32}$'),
 eip_id text NOT NULL,
 vnic_id text NOT NULL,
 cluster_id text NOT NULL,
 namespace text NOT NULL,
 state text NOT NULL CHECK (state IN ('provisioning','available','degraded','failed','deleting','deleted')),
 reason text NOT NULL DEFAULT '',
 reason_message text NOT NULL DEFAULT '',
 version bigint NOT NULL DEFAULT 1 CHECK (version>0),
 native_phase text NOT NULL DEFAULT '',
 applied_private_ip text NOT NULL DEFAULT '',
 native_valid boolean,
 mapping_ready boolean,
 observed_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 last_operation_id uuid NOT NULL,
 PRIMARY KEY (tenant_id,vnic_eip_id),
 UNIQUE (vnic_eip_id),
 UNIQUE (tenant_id,cluster_id,namespace,vnic_eip_id,eip_id),
 FOREIGN KEY (tenant_id,cluster_id,namespace,eip_id) REFERENCES network_eips(tenant_id,cluster_id,namespace,eip_id),
 FOREIGN KEY (tenant_id,vnic_id) REFERENCES network_vnics(tenant_id,vnic_id)
);
CREATE UNIQUE INDEX network_vnic_eip_bindings_vnic_active
 ON network_vnic_eip_bindings(tenant_id,vnic_id) WHERE state<>'deleted';
CREATE INDEX network_vnic_eip_bindings_page
 ON network_vnic_eip_bindings(tenant_id,created_at DESC,vnic_eip_id DESC);

-- One claim row arbitrates SNAT, load balancer and vNIC competition.
ALTER TABLE network_eip_claims ADD COLUMN vnic_eip_id text;
DO $$ DECLARE c record; BEGIN
 FOR c IN SELECT conname FROM pg_constraint
  WHERE contype='c' AND conrelid='network_eip_claims'::regclass
  AND pg_get_expr(conbin,conrelid) LIKE '%vpc_snat%'
 LOOP
  EXECUTE format('ALTER TABLE network_eip_claims DROP CONSTRAINT %I',c.conname);
 END LOOP;
END $$;
ALTER TABLE network_eip_claims ADD CONSTRAINT network_eip_claims_target_check CHECK(
 (target_kind='vpc_snat' AND snat_id IS NOT NULL AND lb_id IS NULL AND vnic_eip_id IS NULL)
 OR (target_kind='load_balancer' AND lb_id IS NOT NULL AND snat_id IS NULL AND vnic_eip_id IS NULL)
 OR (target_kind='vnic' AND vnic_eip_id IS NOT NULL AND snat_id IS NULL AND lb_id IS NULL));
ALTER TABLE network_eip_claims ADD FOREIGN KEY (tenant_id,cluster_id,namespace,vnic_eip_id,eip_id)
 REFERENCES network_vnic_eip_bindings(tenant_id,cluster_id,namespace,vnic_eip_id,eip_id);
CREATE UNIQUE INDEX network_eip_claim_vnic_eip
 ON network_eip_claims(tenant_id,vnic_eip_id) WHERE released_at IS NULL;

-- The five shared resources accept exactly one target. Keep every old branch
-- and add only the binding target; the binding itself never sets parent IDs.
ALTER TABLE network_operations ADD COLUMN vnic_eip_id text;
ALTER TABLE network_operations ADD FOREIGN KEY (tenant_id,vnic_eip_id) REFERENCES network_vnic_eip_bindings(tenant_id,vnic_eip_id);
ALTER TABLE network_operations DROP CONSTRAINT network_operations_one_target;
ALTER TABLE network_operations ADD CONSTRAINT network_operations_one_target CHECK(num_nonnulls(vpc_id,subnet_id,eip_id,snat_id,lb_id,vnic_id,vnic_eip_id)=1);

ALTER TABLE network_reconciliations ADD COLUMN vnic_eip_id text;
ALTER TABLE network_reconciliations ADD FOREIGN KEY (tenant_id,vnic_eip_id) REFERENCES network_vnic_eip_bindings(tenant_id,vnic_eip_id);
ALTER TABLE network_reconciliations DROP CONSTRAINT network_reconciliations_one_target;
ALTER TABLE network_reconciliations ADD CONSTRAINT network_reconciliations_one_target CHECK(num_nonnulls(vpc_id,subnet_id,eip_id,snat_id,lb_id,vnic_id,vnic_eip_id)=1);

ALTER TABLE network_idempotency ADD COLUMN vnic_eip_id text;
ALTER TABLE network_idempotency ADD FOREIGN KEY (tenant_id,vnic_eip_id) REFERENCES network_vnic_eip_bindings(tenant_id,vnic_eip_id);
ALTER TABLE network_idempotency DROP CONSTRAINT network_idempotency_one_target;
ALTER TABLE network_idempotency ADD CONSTRAINT network_idempotency_one_target CHECK(num_nonnulls(vpc_id,subnet_id,eip_id,snat_id,lb_id,vnic_id,vnic_eip_id)=1);

ALTER TABLE network_provider_bindings ADD COLUMN vnic_eip_id text;
ALTER TABLE network_provider_bindings ADD FOREIGN KEY (tenant_id,vnic_eip_id) REFERENCES network_vnic_eip_bindings(tenant_id,vnic_eip_id);
ALTER TABLE network_provider_bindings DROP CONSTRAINT network_provider_bindings_one_target;
ALTER TABLE network_provider_bindings ADD CONSTRAINT network_provider_bindings_one_target CHECK(num_nonnulls(vpc_id,subnet_id,eip_id,snat_id,lb_id,vnic_id,vnic_eip_id)=1);

ALTER TABLE network_resource_history ADD COLUMN vnic_eip_id text;
ALTER TABLE network_resource_history ADD FOREIGN KEY (tenant_id,vnic_eip_id) REFERENCES network_vnic_eip_bindings(tenant_id,vnic_eip_id);
ALTER TABLE network_resource_history DROP CONSTRAINT network_resource_history_one_target;
ALTER TABLE network_resource_history ADD CONSTRAINT network_resource_history_one_target CHECK(num_nonnulls(vpc_id,subnet_id,eip_id,snat_id,lb_id,vnic_id,vnic_eip_id)=1);

ALTER TABLE network_operations ADD UNIQUE (tenant_id,vnic_eip_id,operation_id);
ALTER TABLE network_operations ADD UNIQUE (tenant_id,vnic_eip_id,operation_id,kind);
CREATE UNIQUE INDEX network_operations_vnic_eip_active ON network_operations(tenant_id,vnic_eip_id) WHERE state NOT IN ('succeeded','failed');
ALTER TABLE network_vnic_eip_bindings ADD FOREIGN KEY (tenant_id,vnic_eip_id,last_operation_id)
 REFERENCES network_operations(tenant_id,vnic_eip_id,operation_id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE network_reconciliations ADD UNIQUE (tenant_id,vnic_eip_id);
ALTER TABLE network_provider_bindings ADD UNIQUE (tenant_id,vnic_eip_id);
ALTER TABLE network_resource_history ADD FOREIGN KEY (tenant_id,vnic_eip_id,operation_id)
 REFERENCES network_operations(tenant_id,vnic_eip_id,operation_id);
ALTER TABLE network_idempotency ADD FOREIGN KEY (tenant_id,vnic_eip_id,operation_id,operation_kind)
 REFERENCES network_operations(tenant_id,vnic_eip_id,operation_id,kind);

-- Preserve every existing branch of the closed kind constraints and add the
-- binding branch. Constraints are located by their own expression, never by a
-- guessed name.
DO $$ DECLARE c record; expr text; BEGIN
 FOR c IN SELECT conrelid::regclass AS tbl,conname,pg_get_expr(conbin,conrelid) AS expr
 FROM pg_constraint WHERE contype='c' AND conrelid IN ('network_operations'::regclass,'network_idempotency'::regclass,'network_provider_bindings'::regclass)
 AND (pg_get_expr(conbin,conrelid) LIKE '%create_vpc%' OR pg_get_expr(conbin,conrelid) LIKE '%resource_kind%')
 LOOP
  expr:=c.expr;
  EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I',c.tbl,c.conname);
  IF c.tbl='network_operations'::regclass THEN expr:='('||expr||') OR (vnic_eip_id IS NOT NULL AND kind IN (''bind_eip_vnic'',''delete_vnic_eip''))';
  ELSIF c.tbl='network_idempotency'::regclass THEN expr:='('||expr||') OR (vnic_eip_id IS NOT NULL AND operation_kind=''bind_eip_vnic'')';
  ELSE expr:='('||expr||') OR (vnic_eip_id IS NOT NULL AND resource_kind=''vnic_eip'')'; END IF;
  EXECUTE format('ALTER TABLE %s ADD CONSTRAINT %I CHECK(%s)',c.tbl,c.conname,expr);
 END LOOP;
END $$;
ALTER TABLE network_operations ADD CHECK (kind<>'delete_vnic_eip' OR state<>'failed');
