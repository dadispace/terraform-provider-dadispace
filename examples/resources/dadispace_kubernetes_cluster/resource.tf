resource "dadispace_environment" "production" {
  project_id = var.project_id
  name       = "production"
  type       = "production"
}

data "dadispace_kubernetes_catalog" "selected" {
  project_id     = var.project_id
  environment_id = dadispace_environment.production.id
  region         = var.region
}

locals {
  kubernetes_catalog = jsondecode(data.dadispace_kubernetes_catalog.selected.catalog_json)
}

resource "dadispace_kubernetes_cluster" "primary" {
  project_id       = var.project_id
  environment_id   = dadispace_environment.production.id
  region           = var.region
  catalog_revision = data.dadispace_kubernetes_catalog.selected.revision
  name             = "primary"
  display_name     = "Primary cluster"
  version          = local.kubernetes_catalog.defaults.version
  node_pools = [{
    name = local.kubernetes_catalog.defaults.node_pool_name
    # Node types use the same c1/m1/r1 families as Compute, e.g. "m1.large".
    machine_type  = local.kubernetes_catalog.defaults.machine_type
    desired_nodes = local.kubernetes_catalog.defaults.desired_nodes
    min_nodes     = local.kubernetes_catalog.defaults.min_nodes
    max_nodes     = local.kubernetes_catalog.defaults.max_nodes
    zones         = local.kubernetes_catalog.defaults.zones
  }]
  labels = {
    team = "platform"
  }
  deletion_protection = true
}
