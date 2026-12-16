-- Source: migrations/tenantspace/components_image_close.sql.

-- S3 Image close facts in the original Image acceptance database.
--
-- The pull-target cleaner name, original UID and exact Secret name set are
-- frozen in close_items.target. The S1 writer target receipt gains a retirement
-- timestamp; no second credential/secret database is introduced. The Image
-- project/robot rows stay as historical records, and repository/project
-- retirement never relies on a local soft-delete flag.

ALTER TABLE tenantspace.image_writer_targets
    ADD COLUMN IF NOT EXISTS retired_at timestamptz;

ALTER TABLE tenantspace.close_items
    ADD COLUMN IF NOT EXISTS target jsonb;
