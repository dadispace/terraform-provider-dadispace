data "dadispace_compute_catalog" "selected" {
  project_id = var.project_id
  region     = var.region
}

locals {
  compute_catalog = jsondecode(data.dadispace_compute_catalog.selected.catalog_json)
}
