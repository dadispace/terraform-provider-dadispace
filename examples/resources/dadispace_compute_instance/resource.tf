data "dadispace_compute_catalog" "selected" {
  project_id = var.project_id
  region     = var.region
}

locals {
  compute_catalog = jsondecode(data.dadispace_compute_catalog.selected.catalog_json)
}

resource "dadispace_compute_instance" "web" {
  project_id       = var.project_id
  region           = var.region
  catalog_revision = data.dadispace_compute_catalog.selected.revision
  name             = "web-01"
  display_name     = "Web server"
  machine_type     = local.compute_catalog.defaults.machine_type
  image_id         = local.compute_catalog.defaults.image_id
  root_disk_mib    = local.compute_catalog.defaults.root_disk_mib
  labels = {
    environment = "production"
    service     = "web"
  }
  deletion_protection = true
}
