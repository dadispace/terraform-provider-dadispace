resource "dadispace_environment" "production" {
  project_id         = var.project_id
  name               = "production"
  display_name       = "Production"
  type               = "production"
  rank               = 20
  required_approvals = 2
  labels = {
    team = "platform"
  }
}

# Environments are global within a Project. Each workload chooses its own region.
# terraform import dadispace_environment.production PROJECT_UID/ENVIRONMENT_UID
