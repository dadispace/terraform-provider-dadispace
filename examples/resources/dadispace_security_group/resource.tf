resource "dadispace_environment" "production" {
  project_id = var.project_id
  name       = "production"
  type       = "production"
}

data "dadispace_network_catalog" "selected" {
  project_id = var.project_id
  region     = var.region
}

# Security groups are Project-wide; available_environment_ids limits which
# Environments may use them.
resource "dadispace_security_group" "web" {
  project_id                = var.project_id
  available_to              = "selected"
  available_environment_ids = [dadispace_environment.production.id]
  region                    = var.region
  catalog_revision          = data.dadispace_network_catalog.selected.revision
  name                      = "web-tier"
  display_name              = "Web tier"
  description               = "Public HTTPS only"

  rules = [{
    id        = "public-https"
    direction = "ingress"
    protocol  = "tcp"
    from_port = 443
    to_port   = 443
    cidr      = "0.0.0.0/0"
  }]

  labels = {
    tier = "web"
  }
  deletion_protection = true
}
