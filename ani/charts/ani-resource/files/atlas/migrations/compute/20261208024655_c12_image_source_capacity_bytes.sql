-- Source: migrations/vm/011_image_source_capacity_bytes.sql.

-- 011: declared image source capacity becomes an exact byte value.
--
-- The historical declaration column keeps its GiB meaning for records that
-- declared it, and becomes nullable for byte-only declarations. Backfill runs
-- inside the migration transaction in batches of 1000 rows: a batch is neither
-- a commit point nor a resumable checkpoint.
ALTER TABLE vm.images ADD COLUMN source_capacity_bytes bigint;

DO $$
DECLARE
    bad_count bigint;
    bad_ids text;
BEGIN
    SELECT count(*),
           coalesce(string_agg(id::text, ',' ORDER BY id) FILTER (WHERE rn <= 10), '')
    INTO bad_count, bad_ids
    FROM (
        SELECT id, row_number() OVER (ORDER BY id) AS rn
        FROM vm.images
        WHERE source_capacity_gb IS NOT NULL
          AND (source_capacity_gb <= 0 OR source_capacity_gb > 8589934591)
    ) bad;
    IF bad_count > 0 THEN
        RAISE EXCEPTION 'VM image source capacity migration rejected % row(s); first ids: %',
            bad_count, bad_ids;
    END IF;

    LOOP
        WITH batch AS (
            SELECT id FROM vm.images WHERE source_capacity_bytes IS NULL ORDER BY id LIMIT 1000
        )
        UPDATE vm.images i
        SET source_capacity_bytes = i.source_capacity_gb * 1073741824
        FROM batch
        WHERE i.id = batch.id;
        EXIT WHEN NOT FOUND;
    END LOOP;

    IF EXISTS (SELECT 1 FROM vm.images WHERE source_capacity_bytes IS NULL) THEN
        RAISE EXCEPTION 'VM image source capacity migration left records without a declared byte value';
    END IF;
    IF EXISTS (SELECT 1 FROM vm.images WHERE source_capacity_bytes <= 0) THEN
        RAISE EXCEPTION 'VM image source capacity migration produced a non-positive declaration';
    END IF;
    IF EXISTS (
        SELECT 1 FROM vm.images
        WHERE source_capacity_gb IS NOT NULL
          AND source_capacity_bytes::numeric <> source_capacity_gb::numeric * 1073741824
    ) THEN
        RAISE EXCEPTION 'VM image source capacity migration produced an inconsistent declaration';
    END IF;
END $$;

ALTER TABLE vm.images ALTER COLUMN source_capacity_bytes SET NOT NULL;
ALTER TABLE vm.images ADD CONSTRAINT images_source_capacity_bytes_positive CHECK (source_capacity_bytes > 0);
-- NULL means "no historical GiB declaration"; the original positive CHECK stays and
-- a NULL does not violate it.
ALTER TABLE vm.images ALTER COLUMN source_capacity_gb DROP NOT NULL;
-- numeric comparison avoids bigint overflow inside the constraint itself.
ALTER TABLE vm.images ADD CONSTRAINT images_source_capacity_gb_consistent CHECK (
    source_capacity_gb IS NULL
    OR source_capacity_bytes::numeric = source_capacity_gb::numeric * 1073741824
);
