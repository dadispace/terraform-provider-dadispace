data "dadispace_network_catalog" "selected" {
  project_id = var.project_id
  region     = var.region
}

resource "dadispace_network" "production" {
  project_id       = var.project_id
  region           = var.region
  catalog_revision = data.dadispace_network_catalog.selected.revision
  name             = "production"
  internal         = true
}

resource "dadispace_subnet" "application" {
  project_id          = var.project_id
  network_id          = dadispace_network.production.id
  name                = "application"
  display_name        = "Application subnet"
  region              = var.region
  ipv4_cidr           = "10.40.10.0/24"
  catalog_revision    = data.dadispace_network_catalog.selected.revision
  deletion_protection = true

  labels = {
    tier = "application"
  }
}
