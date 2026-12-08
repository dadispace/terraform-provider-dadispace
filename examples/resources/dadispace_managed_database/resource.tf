resource "dadispace_environment" "production" {
  project_id = var.project_id
  name       = "production"
  type       = "production"
}

data "dadispace_database_catalog" "selected" {
  project_id     = var.project_id
  environment_id = dadispace_environment.production.id
  region         = var.region
}

locals {
  database_catalog = jsondecode(data.dadispace_database_catalog.selected.catalog_json)
}

resource "dadispace_managed_database" "primary" {
  project_id           = var.project_id
  environment_id       = dadispace_environment.production.id
  region               = var.region
  catalog_revision     = data.dadispace_database_catalog.selected.revision
  estimate_receipt     = var.database_estimate_receipt
  estimate_option_code = var.database_estimate_option_code
  name                 = "primary"
  display_name         = "Primary database"
  engine               = local.database_catalog.defaults.engine
  version              = local.database_catalog.defaults.version
  class                = local.database_catalog.defaults.class
  instances            = local.database_catalog.defaults.instances
  storage_gib          = local.database_catalog.defaults.storage_gib
  labels = {
    team = "platform"
  }
  deletion_protection = true
}
