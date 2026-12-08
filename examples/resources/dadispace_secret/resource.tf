resource "dadispace_secret" "generated_session_key" {
  project_id  = var.project_id
  name        = "generated-session-key"
  generate    = true
  length      = 48
  description = "Generated inside DadiSpace and never returned"
}

resource "dadispace_secret" "supplied_api_token" {
  project_id  = var.project_id
  name        = "supplied-api-token"
  value       = var.api_token
  description = "Supplied through a Terraform write-only argument"
}
