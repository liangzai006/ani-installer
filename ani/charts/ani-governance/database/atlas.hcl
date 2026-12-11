locals {
  runtime_role     = getenv("ATLAS_RUNTIME_ROLE")
  migration_role   = getenv("ATLAS_MIGRATION_ROLE")
  revisions_schema = getenv("ATLAS_REVISIONS_SCHEMA")
}

data "template_dir" "migrations" {
  path = "migrations"
  vars = {
    runtime_role_identifier   = replace(local.runtime_role, "\"", "\"\"")
    migration_role_identifier = replace(local.migration_role, "\"", "\"\"")
    runtime_role_literal      = replace(replace(replace(local.runtime_role, "\\", "\\\\"), "'", "''"), "$", "\\044")
    revisions_schema_literal  = replace(replace(replace(local.revisions_schema, "\\", "\\\\"), "'", "''"), "$", "\\044")
  }
}

env "app" {
  src = "file://app/admin/service/schema.sql"
  url = getenv("ATLAS_DATABASE_URL")
  dev = getenv("ATLAS_DEV_URL")
  migration {
    dir              = data.template_dir.migrations.url
    revisions_schema = local.revisions_schema
    exec_order       = LINEAR
    lock_timeout     = "120s"
  }
}
