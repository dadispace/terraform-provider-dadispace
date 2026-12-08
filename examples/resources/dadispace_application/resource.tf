data "dadispace_compute_catalog" "selected" {
  project_id = var.project_id
  region     = var.region
}

resource "dadispace_secret" "api_token" {
  project_id  = var.project_id
  name        = "api-token"
  value       = var.api_token
  description = "API token referenced by the application"
}

resource "dadispace_application" "api" {
  project_id   = var.project_id
  name         = "api"
  display_name = "API"
  region       = var.region
  source_type  = "image"
  image        = "registry.example.com/acme/api"
  digest       = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
  replicas     = 2

  ports = [{
    container_port = 8080
    protocol       = "tcp"
    scheme         = "http"
  }]

  secret_bindings = [{
    environment = "API_TOKEN"
    secret      = dadispace_secret.api_token.name
  }]
}
