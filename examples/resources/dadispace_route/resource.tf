resource "dadispace_route" "public" {
  project_id     = var.project_id
  name           = "public"
  display_name   = "Public application route"
  application_id = var.application_id
  hosts          = ["app.example.com"]
  path           = "/"
  target_port    = 8080
  tls_mode       = "acme"
  enabled        = true
}
