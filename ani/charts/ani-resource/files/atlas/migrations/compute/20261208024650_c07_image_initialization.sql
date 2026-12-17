-- Source: migrations/vm/006_image_initialization.sql.

-- 005: tenant-declared initialization capability for uploaded images.
-- The declaration is attested by the tenant at create time and frozen afterwards;
-- legacy rows keep the empty default, which every projection reads as NONE.

ALTER TABLE vm.images ADD COLUMN initialization_capability text NOT NULL DEFAULT ''
 CHECK(initialization_capability IN ('','NONE','CLOUD_INIT_NOCLOUD'));
