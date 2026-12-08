variable "shop_tls_private_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

variable "shop_certificate_pem" {
  type = string
}
