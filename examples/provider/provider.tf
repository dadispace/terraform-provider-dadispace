terraform {
  required_providers {
    dadispace = {
      source = "dadispace/dadispace"
    }
  }
}

provider "dadispace" {
  # Prefer DADISPACE_ENDPOINT and DADISPACE_TOKEN environment variables.
  default_organization = var.organization_id
  default_project      = var.project_id
}
