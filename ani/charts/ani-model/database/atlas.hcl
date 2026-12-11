variable "runtime_role" {
  type    = string
  default = getenv("ATLAS_RUNTIME_ROLE")
}

data "template_dir" "migrations" {
  path = "migrations"
  vars = {
    runtime_role_identifier = replace(var.runtime_role, "\"", "\"\"")
    runtime_role_literal    = replace(replace(replace(var.runtime_role, "\\", "\\\\"), "'", "''"), "$", "\\044")
  }
}

env "app" {
  url = getenv("ATLAS_DATABASE_URL")
  dev = getenv("ATLAS_DEV_URL")

  migration {
    dir              = data.template_dir.migrations.url
    revisions_schema = "public"
    exec_order       = LINEAR
    lock_timeout     = "120s"
  }
}
