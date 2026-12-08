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
  postgres         = one([for e in local.database_catalog.engines : e if e.engine == "postgres"])
  # Classes follow the db.<family>.<size> naming (t1 burstable, c1, m1, r1);
  # the "-ha" suffix selects a highly available multi-instance topology.
  postgres_ha = one([for c in local.postgres.classes : c if c.code == "db.m1.large-ha"])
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
  engine               = local.postgres.engine
  version              = local.database_catalog.defaults.version
  class                = local.postgres_ha.code
  instances            = local.postgres_ha.instances
  storage_gib          = local.database_catalog.defaults.storage_gib
  labels = {
    team = "platform"
  }
  deletion_protection = true
}

# A managed cache uses the same resource with the redis engine and
# cache.<family>.<size> classes, for example cache.t1.micro.
