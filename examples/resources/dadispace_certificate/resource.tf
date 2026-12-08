resource "dadispace_certificate" "shop" {
  project_id = var.project_id
  name       = "shop-example-com"
  cert_pem   = var.shop_certificate_pem
  # Write-only: never stored in state. Supply it on every apply.
  key_pem = var.shop_tls_private_key
}

# For DadiSpace-managed (ACME) certificates use dadispace_domain with tls_mode = "acme".
