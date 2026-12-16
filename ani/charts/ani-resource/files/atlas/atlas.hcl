locals {
  # Omit unset keys so the selected target names the missing input during
  # config evaluation, before Atlas opens the database or records a revision.
  secondary_runtime_roles = {
    for name in ["ATLAS_COMPUTE_VM_RUNTIME_ROLE", "ATLAS_CENTRAL_SANDBOX_RUNTIME_ROLE"] :
    name => getenv(name) if getenv(name) != ""
  }
  vm_runtime_role      = atlas.env == "compute" ? local.secondary_runtime_roles.ATLAS_COMPUTE_VM_RUNTIME_ROLE : ""
  sandbox_runtime_role = atlas.env == "central" ? local.secondary_runtime_roles.ATLAS_CENTRAL_SANDBOX_RUNTIME_ROLE : ""

  target_vars = {
    network = {
      runtime_role_identifier = replace(getenv("ATLAS_NETWORK_RUNTIME_ROLE"), "\"", "\"\"")
      runtime_role_literal = replace(replace(replace(getenv("ATLAS_NETWORK_RUNTIME_ROLE"), "\\", "\\\\"), "'", "''"), "$", "\\044")
    }
    image = {
      runtime_role_identifier = replace(getenv("ATLAS_IMAGE_RUNTIME_ROLE"), "\"", "\"\"")
      runtime_role_literal = replace(replace(replace(getenv("ATLAS_IMAGE_RUNTIME_ROLE"), "\\", "\\\\"), "'", "''"), "$", "\\044")
    }
    compute = {
      runtime_role_identifier    = replace(getenv("ATLAS_COMPUTE_RUNTIME_ROLE"), "\"", "\"\"")
      runtime_role_literal       = replace(replace(replace(getenv("ATLAS_COMPUTE_RUNTIME_ROLE"), "\\", "\\\\"), "'", "''"), "$", "\\044")
      vm_runtime_role_identifier = replace(local.vm_runtime_role, "\"", "\"\"")
      vm_runtime_role_literal    = replace(replace(replace(local.vm_runtime_role, "\\", "\\\\"), "'", "''"), "$", "\\044")
    }
    central = {
      runtime_role_identifier         = replace(getenv("ATLAS_CENTRAL_RUNTIME_ROLE"), "\"", "\"\"")
      runtime_role_literal            = replace(replace(replace(getenv("ATLAS_CENTRAL_RUNTIME_ROLE"), "\\", "\\\\"), "'", "''"), "$", "\\044")
      sandbox_runtime_role_identifier = replace(local.sandbox_runtime_role, "\"", "\"\"")
      sandbox_runtime_role_literal    = replace(replace(replace(local.sandbox_runtime_role, "\\", "\\\\"), "'", "''"), "$", "\\044")
    }
  }
}

data "template_dir" "selected" {
  path = format("migrations/%s", atlas.env)
  vars = local.target_vars[atlas.env]
}

env "network" {
  url = getenv("ATLAS_NETWORK_DATABASE_URL")
  dev = getenv("ATLAS_NETWORK_DEV_URL")
  migration {
    dir              = data.template_dir.selected.url
    revisions_schema = "atlas_res_network"
    exec_order       = LINEAR
    lock_timeout     = "120s"
  }
}

env "image" {
  url = getenv("ATLAS_IMAGE_DATABASE_URL")
  dev = getenv("ATLAS_IMAGE_DEV_URL")
  migration {
    dir              = data.template_dir.selected.url
    revisions_schema = "atlas_res_image"
    exec_order       = LINEAR
    lock_timeout     = "120s"
  }
}

env "compute" {
  url = getenv("ATLAS_COMPUTE_DATABASE_URL")
  dev = getenv("ATLAS_COMPUTE_DEV_URL")
  migration {
    dir              = data.template_dir.selected.url
    revisions_schema = "atlas_res_compute"
    exec_order       = LINEAR
    lock_timeout     = "120s"
  }
}

env "central" {
  url = getenv("ATLAS_CENTRAL_DATABASE_URL")
  dev = getenv("ATLAS_CENTRAL_DEV_URL")
  migration {
    dir              = data.template_dir.selected.url
    revisions_schema = "atlas_res_central"
    exec_order       = LINEAR
    lock_timeout     = "120s"
  }
}
