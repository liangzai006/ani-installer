-- Source: migrations/vm/012_driver_iso_images.sql.

-- 012: driver ISOs become an accepted tenant image kind.
--
-- The kind is the tenant's declared consumption purpose: the platform never
-- inspects an ISO's content and adds no driver or compatibility state. format
-- already allows iso, so only the kind constraint changes. The constraint name
-- is the one 004's inline CHECK received, and a rename is a real divergence this
-- migration must not paper over.
ALTER TABLE vm.images DROP CONSTRAINT images_kind_check;

ALTER TABLE vm.images ADD CONSTRAINT images_kind_check
    CHECK (kind IN ('DISK_IMAGE', 'INSTALL_ISO', 'DRIVER_ISO'));
