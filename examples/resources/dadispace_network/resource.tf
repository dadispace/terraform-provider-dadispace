resource "dadispace_environment" "production" {
  project_id = var.project_id
  name       = "production"
  type       = "production"
}

data "dadispace_network_catalog" "selected" {
  project_id = var.project_id
  region     = var.region
}

# Networks are Project-wide; available_environment_ids limits which
# Environments may place workloads on them.
resource "dadispace_network" "main" {
  project_id                = var.project_id
  available_to              = "selected"
  available_environment_ids = [dadispace_environment.production.id]
  region                    = var.region
  catalog_revision          = data.dadispace_network_catalog.selected.revision
  name                      = "main"
  display_name              = "Main private network"
  address_allocation        = "automatic"
  internal                  = true
  labels = {
    team = "platform"
  }
  deletion_protection = true
}
