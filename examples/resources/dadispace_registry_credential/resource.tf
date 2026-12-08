# Pull credentials for an external registry. The DadiSpace image registry of
# the Project needs no credential resource: use `dadictl registry login`.
resource "dadispace_registry_credential" "ghcr" {
  project_id = var.project_id
  name       = "ghcr"
  server     = "ghcr.io"
  username   = "acme-bot"
  secret     = var.ghcr_token
}
