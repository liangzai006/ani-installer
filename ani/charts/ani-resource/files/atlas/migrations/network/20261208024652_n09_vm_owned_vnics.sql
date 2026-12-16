-- Source: migrations/0042_vm_owned_vnics.sql.

-- VM-owned primary VNICs are a product ownership relation independent of the
-- consumer binding. Historical and independently created VNICs keep an empty
-- owner. The uniqueness covers deleted rows as well: a VM lifecycle must never
-- accept a second default VNIC through a late replay or a new acceptance.
ALTER TABLE network_vnics ADD COLUMN owner_vm_id uuid;
CREATE UNIQUE INDEX network_vnics_owner_vm_unique
 ON network_vnics(tenant_id,owner_vm_id) WHERE owner_vm_id IS NOT NULL;
