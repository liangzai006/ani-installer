data "template_dir" "migrations" {
  path = "migrations"
  vars = {
    runtime_role_identifier = replace(getenv("ATLAS_RUNTIME_ROLE"), "\"", "\"\"")
    schema_identifier       = replace(getenv("ATLAS_SCHEMA"), "\"", "\"\"")
  }
}

env "app" {
  url = getenv("ATLAS_DATABASE_URL")
  dev = getenv("ATLAS_DEV_URL")
  migration {
    dir              = data.template_dir.migrations.url
    revisions_schema = "atlas_modeldev"
    exec_order       = LINEAR
    lock_timeout     = "120s"
  }
}
