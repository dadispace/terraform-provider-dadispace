data "dadispace_function_catalog" "selected" {
  project_id = var.project_id
  region     = var.region
}

locals {
  functions = jsondecode(data.dadispace_function_catalog.selected.catalog_json)
}

resource "dadispace_function" "resize" {
  project_id       = var.project_id
  region           = var.region
  catalog_revision = data.dadispace_function_catalog.selected.revision
  name             = "image-resize"
  runtime          = local.functions.defaults.runtime
  resource_class   = local.functions.defaults.resource_class # e.g. "256mb"
  artifact_ref     = "registry.example.com/acme/resize@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
  max_instances    = 10

  environment = {
    LOG_LEVEL = "info"
  }

  triggers = [
    { name = "http", kind = "http", enabled = true },
    { name = "nightly", kind = "schedule", schedule = "0 3 * * *", time_zone = "Europe/Paris" },
  ]

  labels = {
    team = "media"
  }
}
