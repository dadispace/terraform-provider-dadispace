resource "dadispace_domain" "apps" {
  project_id = var.project_id
  name       = "apps.example.com"
  tls_mode   = "acme"
  wildcard   = true
}
