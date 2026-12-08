resource "dadispace_private_endpoint" "database" {
  project_id          = var.project_id
  name                = "database-client"
  display_name        = "Application database endpoint"
  endpoint_service_id = var.endpoint_service_id
  region              = var.region
  vpc_id              = var.network_id
  subnet_id           = var.subnet_id
  requested_ipv4      = "auto"
  private_dns_enabled = true
  security_group_ids  = [var.security_group_id]
  deletion_protection = true

  labels = {
    consumer = "application"
  }
}
