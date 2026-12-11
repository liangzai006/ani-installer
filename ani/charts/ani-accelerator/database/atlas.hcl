variable "runtime_role" {
  type    = string
  default = getenv("ATLAS_RUNTIME_ROLE")
}
locals {
  acc_gpu_envelope     = jsondecode(file(getenv("ATLAS_ACC_GPU_CONTRACT_INPUT_FILE")))
  acc_cluster_envelope = jsondecode(file(getenv("ATLAS_ACC_CLUSTER_IDENTITY_INPUT_FILE")))
}
data "template_dir" "migrations" {
  path = "migrations"
  vars = {
    runtime_role_identifier = replace(var.runtime_role, "\"", "\"\"")
    runtime_role_literal    = replace(replace(replace(var.runtime_role, "\\", "\\\\"), "'", "''"), "$", "\\044")
    gpu_input_format        = regex("^ani-acc-atlas-input/v1$", local.acc_gpu_envelope.format)
    gpu_source_sha256       = regex("^[0-9a-f]{64}$", local.acc_gpu_envelope.source_sha256)
    gpu_payload_base64      = regex("^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{4}|[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)$", local.acc_gpu_envelope.payload_base64)
    cluster_input_format   = regex("^ani-acc-atlas-input/v1$", local.acc_cluster_envelope.format)
    cluster_source_sha256  = regex("^[0-9a-f]{64}$", local.acc_cluster_envelope.source_sha256)
    cluster_payload_base64 = regex("^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{4}|[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)$", local.acc_cluster_envelope.payload_base64)
  }
}
env "app" {
  url = getenv("ATLAS_DATABASE_URL")
  dev = getenv("ATLAS_DEV_URL")
  migration {
    dir              = data.template_dir.migrations.url
    revisions_schema = "atlas_acc"
    exec_order       = LINEAR
    lock_timeout     = "120s"
  }
}
