-- Source: migrations/0037_network_cluster_identity_receipts.sql.

-- Owner-only, per-accepted-request identity handoff. No global cluster alias.
CREATE TABLE network_cluster_identity_receipts (
 family text NOT NULL CHECK(family IN ('platform','default_egress','attachment')),
 tenant_id text NOT NULL DEFAULT '',
 request_partition text NOT NULL,
 request_key text NOT NULL CHECK(request_key<>''),
 from_cluster_id text NOT NULL CHECK(from_cluster_id<>''),
 to_cluster_id text NOT NULL CHECK(to_cluster_id<>'' AND to_cluster_id<>from_cluster_id),
 resource_id text NOT NULL CHECK(resource_id<>''),
 operation_id text NOT NULL CHECK(operation_id<>''),
 fingerprint_version integer NOT NULL CHECK(fingerprint_version IN (1,2)),
 fingerprint text NOT NULL CHECK(fingerprint ~ '^[0-9a-f]{64}$'),
 frozen_digest text NOT NULL CHECK(frozen_digest ~ '^[0-9a-f]{64}$'),
 anchor jsonb NOT NULL CHECK(jsonb_typeof(anchor)='object'),
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(family,tenant_id,request_partition,request_key,to_cluster_id),
 UNIQUE(family,tenant_id,request_partition,request_key,from_cluster_id),
 CHECK((family='attachment' AND tenant_id ~ '^[0-9a-f-]{36}$') OR (family<>'attachment' AND tenant_id=''))
);
CREATE FUNCTION network_cluster_identity_receipt_immutable() RETURNS trigger
LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'network cluster identity receipts are append-only'; END $$;
CREATE TRIGGER network_cluster_identity_receipt_immutable BEFORE UPDATE OR DELETE
 ON network_cluster_identity_receipts FOR EACH ROW EXECUTE FUNCTION network_cluster_identity_receipt_immutable();
