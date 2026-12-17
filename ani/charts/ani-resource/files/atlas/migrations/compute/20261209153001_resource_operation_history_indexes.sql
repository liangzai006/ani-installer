CREATE INDEX vm_operations_history
    ON vm.operations (tenant_id, vm_id, created_at DESC, id DESC);

CREATE INDEX instance_operations_history
    ON instance.instance_operations (tenant_id, instance_id, created_at DESC, operation_id DESC);
