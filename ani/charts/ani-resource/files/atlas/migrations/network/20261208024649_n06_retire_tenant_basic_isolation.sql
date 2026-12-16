-- Source: migrations/0039_retire_tenant_basic_isolation.sql.

-- Export verified original BNI identities before running this migration.
-- Every old writer must be stopped; the new runtime never reads these columns.
ALTER TABLE network_tenant_namespaces DROP COLUMN basic_isolation_name, DROP COLUMN basic_isolation_uid;
