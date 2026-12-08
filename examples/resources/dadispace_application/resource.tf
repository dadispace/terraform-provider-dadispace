resource "dadispace_environment" "production" {
  project_id = var.project_id
  name       = "production"
  type       = "production"
}

data "dadispace_application_catalog" "selected" {
  project_id = var.project_id
  region     = var.region
}

locals {
  apps = jsondecode(data.dadispace_application_catalog.selected.catalog_json)
  # App sizes: t1.nano / t1.micro (burstable), c1.*, m1.* and r1.*.
  size    = one([for s in local.apps.sizes : s if s.code == "t1.micro"])
  profile = one([for p in local.apps.profiles : p if p.digest == local.size.profile_digest])
}

resource "dadispace_secret" "api_token" {
  project_id  = var.project_id
  name        = "api-token"
  value       = var.api_token
  description = "API token referenced by the application"
}

# Deploy an immutable image digest.
resource "dadispace_application" "api" {
  project_id       = var.project_id
  environment_id   = dadispace_environment.production.id
  name             = "api"
  display_name     = "API"
  region           = var.region
  size_code        = local.size.code
  profile_code     = local.profile.code
  profile_revision = local.profile.revision
  profile_digest   = local.profile.digest
  source_type      = "image"
  image            = "registry.example.com/acme/api"
  digest           = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
  replicas         = 2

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

# Build from Git with buildpacks through a connected repository.
resource "dadispace_git_repository" "web" {
  project_id = var.project_id
  name       = "web"
  url        = "https://github.com/acme/web.git"
  auth_type  = "public"
}

resource "dadispace_application" "web" {
  project_id        = var.project_id
  environment_id    = dadispace_environment.production.id
  name              = "web"
  display_name      = "Web"
  region            = var.region
  size_code         = local.size.code
  profile_code      = local.profile.code
  profile_revision  = local.profile.revision
  profile_digest    = local.profile.digest
  source_type       = "git"
  git_repository_id = dadispace_git_repository.web.id
  git_ref           = "main"
  build_method      = "buildpack"

  ports = [{
    container_port = 8080
  }]
}
