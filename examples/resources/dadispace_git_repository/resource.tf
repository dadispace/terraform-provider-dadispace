resource "dadispace_git_repository" "api" {
  project_id = var.project_id
  name       = "api"
  url        = "https://github.com/acme/api.git"
  auth_type  = "token"
  username   = "x-access-token"
  # Write-only access token; never stored in state.
  secret = var.git_token
}
