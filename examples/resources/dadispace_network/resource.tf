resource "dadispace_environment" "production" {
  project_id = var.project_id
  name       = "production"
  type       = "production"
}

data "dadispace_network_catalog" "selected" {
  project_id = var.project_id
  region     = var.region
}

resource "dadispace_network" "main" {
  project_id         = var.project_id
  environment_id     = dadispace_environment.production.id
  region             = var.region
  catalog_revision   = data.dadispace_network_catalog.selected.revision
  name               = "main"
  display_name       = "Main private network"
  address_allocation = "automatic"
  internal           = true
  labels = {
    team = "platform"
  }
  deletion_protection = true
}
