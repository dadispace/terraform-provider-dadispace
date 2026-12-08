resource "dadispace_environment" "production" {
  project_id = var.project_id
  name       = "production"
  type       = "production"
}

data "dadispace_storage_catalog" "selected" {
  project_id = var.project_id
  region     = var.region
}

locals {
  storage_catalog = jsondecode(data.dadispace_storage_catalog.selected.catalog_json)
}

resource "dadispace_block_volume" "data" {
  project_id       = var.project_id
  environment_id   = dadispace_environment.production.id
  region           = var.region
  catalog_revision = data.dadispace_storage_catalog.selected.revision
  name             = "application-data"
  display_name     = "Application data"
  storage_class    = local.storage_catalog.defaults.storage_class
  size_gib         = local.storage_catalog.defaults.size_gib
  access_mode      = local.storage_catalog.defaults.access_mode
  encrypted        = true
  labels = {
    service = "api"
  }
  deletion_protection = true
}
