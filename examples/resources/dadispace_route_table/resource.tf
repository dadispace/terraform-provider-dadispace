data "dadispace_network_catalog" "selected" {
  project_id = var.project_id
  region     = var.region
}

resource "dadispace_route_table" "private" {
  project_id       = var.project_id
  network_id       = var.network_id
  region           = var.region
  catalog_revision = data.dadispace_network_catalog.selected.revision
  name             = "private"
  display_name     = "Private routes"
  subnet_ids       = var.subnet_ids

  labels = {
    environment = "production"
    exposure    = "private"
  }
  deletion_protection = true
}
