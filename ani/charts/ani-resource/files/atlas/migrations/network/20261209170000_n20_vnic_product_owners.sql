-- Generalize the VM-only owned VNIC owner into a product owner (vm/container).
-- The owner relation is independent of the current consumer binding, and the
-- uniqueness still covers deleted rows: one owner lifecycle accepts only one
-- default VNIC, even through a late replay.
ALTER TABLE network_vnics RENAME COLUMN owner_vm_id TO owner_id;
ALTER TABLE network_vnics ADD COLUMN owner_kind text;
UPDATE network_vnics SET owner_kind='vm' WHERE owner_id IS NOT NULL;

ALTER TABLE network_vnics
  ADD CONSTRAINT network_vnics_owner_pair_check CHECK (
    (owner_kind IS NULL AND owner_id IS NULL) OR
    (owner_kind IS NOT NULL AND owner_kind IN ('vm','container') AND owner_id IS NOT NULL)
  );

DROP INDEX network_vnics_owner_vm_unique;
CREATE UNIQUE INDEX network_vnics_owner_unique
  ON network_vnics(tenant_id,owner_kind,owner_id)
  WHERE owner_id IS NOT NULL;
