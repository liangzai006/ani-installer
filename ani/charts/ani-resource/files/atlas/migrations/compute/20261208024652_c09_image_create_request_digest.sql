-- Recompute CREATE digests from the historical acceptance snapshot. The
-- snapshot and its original key are authoritative even if the image has since changed.
CREATE FUNCTION vm.atlas_c09_json_string(value text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT
RETURN replace(replace(replace(replace(replace(
    to_json(value)::text, '<', E'\\u003c'), '>', E'\\u003e'), '&', E'\\u0026'),
    U&'\2028', E'\\u2028'), U&'\2029', E'\\u2029');

DO $migration$
DECLARE
    request record;
    snapshot jsonb;
    os jsonb;
    modes jsonb;
    mode_fields text;
    size_gib bigint;
    size_bytes bigint;
    fields_prefix text;
    fields_suffix text;
    payload_prefix text;
    payload_suffix constant text := ',"expected_version":0,"update_mask":null}';
    old_digest text;
    new_digest text;
    changed bigint;
BEGIN
    FOR request IN
        SELECT tenant_id, image_id, idempotency_key, request_digest, record
          FROM vm.image_requests
         WHERE action = '/vm.v1.VMImageService/CreateImage'
           AND NOT (record ? 'InitializationCapability')
         ORDER BY tenant_id, idempotency_key
         FOR UPDATE
    LOOP
        snapshot := request.record;
        os := snapshot->'OS';
        modes := os->'BootModes';
        size_gib := coalesce((snapshot->>'SourceCapacityGB')::bigint, 0);
        size_bytes := coalesce((snapshot->>'SourceCapacityBytes')::bigint, 0);

        IF jsonb_typeof(snapshot) <> 'object'
           OR snapshot->>'TenantID' IS DISTINCT FROM request.tenant_id::text
           OR snapshot->>'ID' IS DISTINCT FROM request.image_id::text
           OR request.tenant_id = '00000000-0000-0000-0000-000000000000'
           OR request.image_id = '00000000-0000-0000-0000-000000000000'
           OR snapshot->>'MediaKey' IS DISTINCT FROM 'vmimg:' || request.image_id::text
           OR coalesce(snapshot->>'Kind', '') NOT IN ('DISK_IMAGE', 'INSTALL_ISO', 'DRIVER_ISO')
           OR snapshot->>'Format' IS DISTINCT FROM (CASE WHEN snapshot->>'Kind' = 'DISK_IMAGE' THEN 'qcow2' ELSE 'iso' END)
           OR coalesce(length(btrim(snapshot->>'Name', U&'\0009\000a\000b\000c\000d\0020\0085\00a0\1680\2000\2001\2002\2003\2004\2005\2006\2007\2008\2009\200a\2028\2029\202f\205f\3000')), 0) NOT BETWEEN 1 AND 80
           OR length(coalesce(snapshot->>'Description', '')) > 512
           OR size_gib NOT BETWEEN 0 AND 8589934591 OR size_bytes < 0
           OR (size_gib = 0 AND size_bytes = 0)
           OR (size_gib > 0 AND size_bytes > 0 AND size_gib::numeric * 1073741824 <> size_bytes)
           OR coalesce(snapshot->>'State', '') NOT IN ('PREPARING', 'IMPORTING', 'READY', 'FAILED', 'UNAVAILABLE', 'DELETING', 'DELETED')
           OR coalesce(snapshot->>'CleanupState', '') NOT IN ('NONE', 'PENDING', 'RUNNING', 'COMPLETE', 'BLOCKED')
           OR coalesce((snapshot->>'Version')::bigint, 0) < 1
           OR coalesce(snapshot->>'Reason', '') NOT IN ('', 'VM_IMAGE_UPLOAD_DISABLED', 'UPLOAD_DEADLINE_EXCEEDED',
                'UPLOAD_REJECTED', 'CAPACITY_INSUFFICIENT', 'SOURCE_VALIDATION_FAILED', 'SOURCE_IDENTITY_CHANGED',
                'NAMESPACE_INVALID', 'NATIVE_CLEANUP_BLOCKED', 'VM_IMAGE_DEPENDENCY_UNAVAILABLE',
                'VM_IMAGE_NATIVE_IDENTITY_CHANGED', 'VM_IMAGE_UNAVAILABLE', 'VM_SUPERSEDED_BY_DELETE')
           OR coalesce(jsonb_typeof(os), 'null') NOT IN ('null', 'object')
           OR EXISTS (
                SELECT 1 FROM jsonb_each(snapshot) AS field(key, value)
                 WHERE (field.key IN ('Name', 'Description', 'Reason', 'MediaKey', 'TenantID', 'ID', 'Kind',
                                     'Format', 'State', 'CleanupState')
                        AND jsonb_typeof(field.value) NOT IN ('string', 'null'))
                    OR (field.key IN ('Version', 'SourceCapacityGB', 'SourceCapacityBytes')
                        AND jsonb_typeof(field.value) NOT IN ('number', 'null'))
           )
        THEN
            RAISE EXCEPTION 'invalid VM image creation snapshot for tenant %, image %', request.tenant_id, request.image_id;
        END IF;

        IF EXISTS (
            SELECT 1
              FROM unnest(ARRAY['OSFamily','OSVersion','Architecture','Firmware','RootBus','DataBus','NICModel']) AS field(name)
             WHERE coalesce(jsonb_typeof(os->field.name), 'null') NOT IN ('string', 'null')
        ) THEN
            RAISE EXCEPTION 'invalid VM image source OS for tenant %, image %', request.tenant_id, request.image_id;
        END IF;

        -- The original optional recommendation is serialized in this order.
        mode_fields := CASE modes
            WHEN '["bios"]'::jsonb THEN ',"BootModes":["bios"]'
            WHEN '["uefi"]'::jsonb THEN ',"BootModes":["uefi"]'
            WHEN '["bios","uefi"]'::jsonb THEN ',"BootModes":["bios","uefi"]'
            ELSE ''
        END;
        IF coalesce(modes, 'null'::jsonb) NOT IN ('null'::jsonb, '[]'::jsonb)
           AND (mode_fields = '' OR snapshot->>'Kind' = 'DRIVER_ISO')
        THEN
            RAISE EXCEPTION 'invalid VM image boot modes for tenant %, image %', request.tenant_id, request.image_id;
        END IF;

        -- Match encoding/json struct field order and escaping, not jsonb text
        -- order. The digest's CREATE target is empty and its update mask nil.
        fields_prefix := '{"Name":' || vm.atlas_c09_json_string(snapshot->>'Name') ||
            ',"Description":' || vm.atlas_c09_json_string(coalesce(snapshot->>'Description', '')) ||
            ',"Kind":' || vm.atlas_c09_json_string(snapshot->>'Kind') ||
            ',"Format":' || vm.atlas_c09_json_string(snapshot->>'Format');
        fields_suffix := ',"Size":' || size_gib || ',"OS":{"OSFamily":' ||
            vm.atlas_c09_json_string(coalesce(os->>'OSFamily', '')) ||
            ',"OSVersion":' || vm.atlas_c09_json_string(coalesce(os->>'OSVersion', '')) ||
            ',"Architecture":' || vm.atlas_c09_json_string(coalesce(os->>'Architecture', '')) ||
            ',"Firmware":' || vm.atlas_c09_json_string(coalesce(os->>'Firmware', '')) ||
            ',"RootBus":' || vm.atlas_c09_json_string(coalesce(os->>'RootBus', '')) ||
            ',"DataBus":' || vm.atlas_c09_json_string(coalesce(os->>'DataBus', '')) ||
            ',"NICModel":' || vm.atlas_c09_json_string(coalesce(os->>'NICModel', '')) ||
            mode_fields || '}}';
        payload_prefix := '{"action":"/vm.v1.VMImageService/CreateImage","tenant":' ||
            vm.atlas_c09_json_string(request.tenant_id::text) || ',"target":"","fields":';
        old_digest := encode(sha256(convert_to(payload_prefix || fields_prefix || fields_suffix || payload_suffix, 'UTF8')), 'hex');
        new_digest := encode(sha256(convert_to(payload_prefix || fields_prefix ||
            ',"InitializationCapability":"NONE"' || fields_suffix || payload_suffix, 'UTF8')), 'hex');

        IF request.request_digest = new_digest THEN
            CONTINUE;
        END IF;
        IF request.request_digest IS DISTINCT FROM old_digest THEN
            RAISE EXCEPTION 'VM image digest does not match its creation snapshot for tenant %, image %', request.tenant_id, request.image_id;
        END IF;
        UPDATE vm.image_requests
           SET request_digest = new_digest
         WHERE tenant_id = request.tenant_id AND image_id = request.image_id
           AND idempotency_key = request.idempotency_key AND request_digest = request.request_digest
           AND action = '/vm.v1.VMImageService/CreateImage';
        GET DIAGNOSTICS changed = ROW_COUNT;
        IF changed <> 1 THEN
            RAISE EXCEPTION 'VM image digest migration lost a locked request for tenant %, image %', request.tenant_id, request.image_id;
        END IF;
    END LOOP;
END;
$migration$;

DROP FUNCTION vm.atlas_c09_json_string(text);
