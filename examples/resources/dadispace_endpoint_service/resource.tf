resource "dadispace_endpoint_service" "database" {
  project_id               = var.project_id
  name                     = "database-service"
  display_name             = "Private database service"
  region                   = var.region
  backend_load_balancer_id = var.private_load_balancer_id
  acceptance_required      = true
  deletion_protection      = true

  port_mappings = [{
    protocol      = "tcp"
    frontend_port = 5432
    backend_port  = 5432
  }]

  allowed_consumers = [{
    type = "organization"
    id   = var.consumer_organization_id
  }]

  labels = {
    service = "database"
  }
}
