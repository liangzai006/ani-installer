-- Hold the image and reference rows until this Atlas file commits. Rewrite only
-- HELD fingerprints whose previous bytes still match the registered source.
CREATE FUNCTION vm.atlas_c11_json_string(value text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT
RETURN replace(replace(replace(replace(replace(
    to_json(value)::text, '<', E'\\u003c'), '>', E'\\u003e'), '&', E'\\u0026'),
    U&'\2028', E'\\u2028'), U&'\2029', E'\\u2029');

DO $migration$
DECLARE
    pin record;
    old_digest text;
    new_digest text;
    prefix text;
    suffix text;
    changed bigint;
BEGIN
    FOR pin IN
        SELECT r.tenant_id, r.vm_id, r.consumer_kind, r.consumer_id, r.image_id,
               r.source_fingerprint, i.kind, i.source_sha256, i.native
          FROM vm.image_source_references r
          JOIN vm.images i ON i.tenant_id = r.tenant_id AND i.id = r.image_id
         WHERE r.state = 'HELD'
         ORDER BY r.tenant_id, r.vm_id, r.consumer_kind, r.consumer_id
         FOR UPDATE OF r, i
    LOOP
        IF coalesce(jsonb_typeof(pin.native), 'null') NOT IN ('object', 'null')
           OR EXISTS (
                SELECT 1 FROM unnest(ARRAY['Namespace','PVCName','PVCUID']) AS field(name)
                 WHERE coalesce(jsonb_typeof(pin.native->field.name), 'null') NOT IN ('string', 'null')
           )
        THEN
            RAISE EXCEPTION 'invalid VM image source identity for tenant %, VM %, consumer %/%, image %',
                pin.tenant_id, pin.vm_id, pin.consumer_kind, pin.consumer_id, pin.image_id;
        END IF;

        prefix := '{"Namespace":' || vm.atlas_c11_json_string(coalesce(pin.native->>'Namespace', '')) ||
            ',"PVCName":' || vm.atlas_c11_json_string(coalesce(pin.native->>'PVCName', '')) ||
            ',"PVCUID":' || vm.atlas_c11_json_string(coalesce(pin.native->>'PVCUID', '')) ||
            ',"Checksum":';
        suffix := ',"VolumeMode":' ||
            CASE WHEN pin.kind = 'DISK_IMAGE' THEN '"Block"' ELSE '"Filesystem"' END ||
            ',"Kind":' || vm.atlas_c11_json_string(pin.kind) || '}';
        old_digest := encode(sha256(convert_to(prefix || vm.atlas_c11_json_string(pin.source_sha256) || suffix, 'UTF8')), 'hex');
        new_digest := encode(sha256(convert_to(prefix || '""' || suffix, 'UTF8')), 'hex');

        IF pin.source_fingerprint IS DISTINCT FROM old_digest THEN
            RAISE EXCEPTION 'HELD VM image fingerprint differs from registered source for tenant %, VM %, consumer %/%, image %',
                pin.tenant_id, pin.vm_id, pin.consumer_kind, pin.consumer_id, pin.image_id;
        END IF;
        UPDATE vm.image_source_references
           SET source_fingerprint = new_digest
         WHERE tenant_id = pin.tenant_id AND vm_id = pin.vm_id
           AND consumer_kind = pin.consumer_kind AND consumer_id = pin.consumer_id
           AND image_id = pin.image_id AND source_fingerprint = pin.source_fingerprint
           AND state = 'HELD';
        GET DIAGNOSTICS changed = ROW_COUNT;
        IF changed <> 1 THEN
            RAISE EXCEPTION 'VM image source fingerprint migration lost locked reference for tenant %, VM %, consumer %/%, image %',
                pin.tenant_id, pin.vm_id, pin.consumer_kind, pin.consumer_id, pin.image_id;
        END IF;
    END LOOP;
END;
$migration$;

DROP FUNCTION vm.atlas_c11_json_string(text);

-- Source: migrations/vm/010_retire_image_verification.sql.

-- Apply this migration after all old Res writers have stopped, registered
-- verifier Jobs and their Pods have exited, and HELD pins have been rehashed.
-- The checks below validate stored ownership, not Kubernetes object deletion.
DO $$
DECLARE
    invalid_request record;
    invalid_job record;
BEGIN
    SELECT tenant_id, image_id, action, idempotency_key INTO invalid_request
      FROM vm.image_requests
     WHERE record->>'ID' IS DISTINCT FROM image_id::text
        OR record->>'TenantID' IS DISTINCT FROM tenant_id::text
     LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'VM image snapshot identity differs for tenant %, image %, request %/%',
            invalid_request.tenant_id, invalid_request.image_id,
            invalid_request.action, invalid_request.idempotency_key;
    END IF;

    WITH registrations (tenant_id, image_id, action, idempotency_key, native, cleanup) AS (
        SELECT tenant_id, id::text, NULL::text, NULL::text, native, cleanup
          FROM vm.images
        UNION ALL
        SELECT tenant_id, record->>'ID', action, idempotency_key, record->'Native', record->'Cleanup'
          FROM vm.image_requests
    )
    SELECT registration.tenant_id, registration.image_id,
           registration.action, registration.idempotency_key, job.ref
      INTO invalid_job
      FROM registrations registration
      CROSS JOIN LATERAL jsonb_array_elements(
          CASE WHEN jsonb_typeof(registration.cleanup) = 'array' THEN registration.cleanup ELSE '[]'::jsonb END
      ) AS job(ref)
      CROSS JOIN LATERAL (VALUES ('vmi-verify-' || replace(registration.image_id, '-', ''))) AS expected(name)
     WHERE job.ref->>'Kind' = 'Job'
       AND (
           coalesce(registration.native->>'Namespace', '') = ''
           OR job.ref->>'Namespace' IS DISTINCT FROM registration.native->>'Namespace'
           OR job.ref->>'Name' IS DISTINCT FROM expected.name
           OR coalesce(job.ref->>'UID', '') = ''
           OR (nullif(registration.native->>'JobUID', '') IS NOT NULL
               AND job.ref->>'UID' IS DISTINCT FROM registration.native->>'JobUID')
           OR (nullif(registration.native->>'JobName', '') IS NOT NULL
               AND registration.native->>'JobName' IS DISTINCT FROM expected.name)
       )
     LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'invalid verifier Job cleanup for tenant %, image %, request %/%, reference %',
            invalid_job.tenant_id, invalid_job.image_id,
            invalid_job.action, invalid_job.idempotency_key, invalid_job.ref;
    END IF;
END;
$$;

UPDATE vm.images
   SET state = 'IMPORTING',
       version = version + 1,
       lease_token = NULL,
       lease_until = NULL,
       next_attempt_at = now(),
       attempt_count = 0,
       updated_at = now()
 WHERE state = 'VERIFYING';

UPDATE vm.images
   SET native = native - ARRAY['JobName', 'JobUID', 'PodUID', 'VerifierImage', 'AnnotationResourceVersion']
 WHERE jsonb_typeof(native) = 'object'
   AND native ?| ARRAY['JobName', 'JobUID', 'PodUID', 'VerifierImage', 'AnnotationResourceVersion'];

UPDATE vm.images
   SET cleanup = (
       SELECT coalesce(jsonb_agg(ref ORDER BY ordinal), '[]'::jsonb)
         FROM jsonb_array_elements(cleanup) WITH ORDINALITY AS objects(ref, ordinal)
        WHERE ref->>'Kind' IS DISTINCT FROM 'Job'
   )
 WHERE jsonb_typeof(cleanup) = 'array'
   AND cleanup @> '[{"Kind":"Job"}]'::jsonb;

-- Each snapshot keeps its own Native data and frozen response identity.
WITH retired_native_keys (keys) AS (
    VALUES (ARRAY['JobName', 'JobUID', 'PodUID', 'VerifierImage', 'AnnotationResourceVersion'])
)
UPDATE vm.image_requests
   SET record = (record - ARRAY['SourceChecksumBytes', 'SourceSHA256'])
       || CASE WHEN jsonb_typeof(record->'Native') = 'object' AND (record->'Native') ?| keys
              THEN jsonb_build_object('Native', (record->'Native') - keys)
              ELSE '{}'::jsonb
          END
       || CASE WHEN record->>'State' = 'VERIFYING'
              THEN jsonb_build_object('State', 'IMPORTING')
              ELSE '{}'::jsonb
          END
       || CASE WHEN jsonb_typeof(record->'Cleanup') = 'array'
                    AND (record->'Cleanup') @> '[{"Kind":"Job"}]'::jsonb
              THEN jsonb_build_object('Cleanup', (
                  SELECT coalesce(jsonb_agg(ref ORDER BY ordinal), '[]'::jsonb)
                    FROM jsonb_array_elements(record->'Cleanup') WITH ORDINALITY AS objects(ref, ordinal)
                   WHERE ref->>'Kind' IS DISTINCT FROM 'Job'
              ))
              ELSE '{}'::jsonb
          END
  FROM retired_native_keys
 WHERE record ?| ARRAY['SourceChecksumBytes', 'SourceSHA256']
    OR (record->'Native') ?| keys
    OR record->>'State' = 'VERIFYING'
    OR (record->'Cleanup') @> '[{"Kind":"Job"}]'::jsonb;

ALTER TABLE vm.images DROP CONSTRAINT images_state_check;
ALTER TABLE vm.images ADD CONSTRAINT images_state_check
  CHECK (state IN (
    'PREPARING','IMPORTING','READY','FAILED',
    'UNAVAILABLE','DELETING','DELETED'
  ));
ALTER TABLE vm.images
  DROP COLUMN source_checksum_bytes,
  DROP COLUMN source_sha256;
