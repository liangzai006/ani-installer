-- Source: migrations/0041_platform_create_dispatch.sql.

-- Legacy records have no reliable dispatch history. New intents written by
-- the updated service explicitly start with create_dispatched=false.
ALTER TABLE network_platform_resources
 ADD COLUMN create_dispatched boolean NOT NULL DEFAULT true;
