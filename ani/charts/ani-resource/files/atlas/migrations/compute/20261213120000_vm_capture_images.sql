-- VM system-disk capture: image origin, frozen source identity and the single
-- clone-submission window. Upload rows keep their existing rules through the
-- original defaults and the origin-scoped CHECKs.

ALTER TABLE vm.images
  ADD COLUMN origin text NOT NULL DEFAULT 'UPLOAD',
  ADD COLUMN source_vm_id uuid,
  ADD COLUMN source_vm_name text NOT NULL DEFAULT '',
  ADD COLUMN capture_operation_id uuid,
  ADD COLUMN capture_source jsonb NOT NULL DEFAULT '{}'::jsonb,
  ADD COLUMN capture_submit_state text NOT NULL DEFAULT '';

ALTER TABLE vm.images DROP CONSTRAINT images_format_check;
ALTER TABLE vm.images ADD CONSTRAINT images_format_check
  CHECK (format IN ('qcow2','iso','raw'));

ALTER TABLE vm.images
  ADD CONSTRAINT images_origin_valid
    CHECK (origin IN ('UPLOAD','VM_CAPTURE')),
  ADD CONSTRAINT images_origin_format_consistent CHECK (
    (origin='UPLOAD' AND format IN ('qcow2','iso'))
    OR (origin='VM_CAPTURE' AND kind='DISK_IMAGE' AND format='raw')
  ),
  ADD CONSTRAINT images_capture_source_object
    CHECK (jsonb_typeof(capture_source)='object'),
  ADD CONSTRAINT images_capture_origin_consistent CHECK (
    (origin='UPLOAD' AND source_vm_id IS NULL AND source_vm_name=''
      AND capture_operation_id IS NULL AND capture_source='{}'::jsonb)
    OR (origin='VM_CAPTURE' AND source_vm_id IS NOT NULL
      AND capture_operation_id IS NOT NULL)
  ),
  ADD CONSTRAINT images_capture_submission_valid CHECK (
    (origin='UPLOAD' AND capture_submit_state='')
    OR (origin='VM_CAPTURE'
      AND capture_submit_state IN ('NOT_SENT','UNRESOLVED','OBSERVED','REJECTED')
      AND (state <> 'FAILED' OR cleanup_state <> 'NONE')
      AND (capture_source='{}'::jsonb
           OR COALESCE(btrim(capture_source->>'target_storage_class'),'')<>'')
      AND (capture_submit_state='NOT_SENT' OR capture_source<>'{}'::jsonb)
      AND (capture_submit_state='OBSERVED') =
          (COALESCE(native->>'DVUID','')<>'')
      AND (capture_submit_state<>'UNRESOLVED'
           OR (state IN ('PREPARING','DELETING','FAILED') AND cleanup_state<>'COMPLETE'))
      AND (state NOT IN ('IMPORTING','READY','UNAVAILABLE')
           OR capture_submit_state='OBSERVED'))
  ),
  ADD CONSTRAINT images_source_vm_fk
    FOREIGN KEY (tenant_id,source_vm_id)
    REFERENCES vm.virtual_machines(tenant_id,id),
  ADD CONSTRAINT images_capture_operation_fk
    FOREIGN KEY (tenant_id,capture_operation_id)
    REFERENCES vm.operations(tenant_id,id);

CREATE UNIQUE INDEX vm_image_capture_operation
  ON vm.images(tenant_id,capture_operation_id)
  WHERE capture_operation_id IS NOT NULL;

ALTER TABLE vm.images DROP CONSTRAINT images_source_capacity_bytes_positive;
ALTER TABLE vm.images ADD CONSTRAINT images_source_capacity_valid CHECK (
  (origin='UPLOAD' AND source_capacity_bytes>0)
  OR (origin='VM_CAPTURE' AND source_capacity_gb IS NULL AND (
    (capture_source='{}'::jsonb AND source_capacity_bytes=0
      AND state IN ('PREPARING','FAILED','DELETING','DELETED'))
    OR (capture_source<>'{}'::jsonb AND source_capacity_bytes>0)
  ))
);
