# SPDX-FileCopyrightText: 2026 DadiSpace
# SPDX-License-Identifier: MPL-2.0
#
# Complete DadiSpace stack: Project -> Environment -> private network ->
# Compute instance + managed PostgreSQL + Application, all owned by one
# Environment and sized from the regional catalogs.
terraform {
  required_version = ">= 1.11.0"
  required_providers {
    dadispace = {
      source  = "dadispace/dadispace"
      version = "~> 0.2"
    }
  }
}

variable "organization_id" {
  type        = string
  description = "Existing DadiSpace Organization ID or UID."
}

variable "region" {
  type        = string
  description = "Admitted DadiSpace region code."
  default     = "eu-central-1"
}

variable "max_monthly_eur" {
  type        = string
  description = "Highest accepted published monthly price per priced resource."
  default     = "100"
}

variable "database_estimate_receipt" {
  type        = string
  description = "consent.receipt from an explicitly approved database estimate."
  sensitive   = true
  ephemeral   = true
  default     = null
}

variable "database_estimate_option_code" {
  type        = string
  description = "consent.option_code from the same approved estimate."
  sensitive   = true
  ephemeral   = true
  default     = null
}

provider "dadispace" {
  # DADISPACE_ENDPOINT and DADISPACE_TOKEN stay outside configuration and state.
  default_organization = var.organization_id
}

# --- Project and Environment (both global) ---------------------------------

resource "dadispace_project" "shop" {
  name         = "shop"
  display_name = "Shop"
}

resource "dadispace_environment" "production" {
  project_id         = dadispace_project.shop.id
  name               = "production"
  type               = "production"
  rank               = 20
  required_approvals = 1
}

# --- Private network --------------------------------------------------------

data "dadispace_network_catalog" "net" {
  project_id = dadispace_project.shop.id
  region     = var.region
}

resource "dadispace_network" "main" {
  project_id         = dadispace_project.shop.id
  environment_id     = dadispace_environment.production.id
  region             = var.region
  catalog_revision   = data.dadispace_network_catalog.net.revision
  name               = "main"
  address_allocation = "automatic"
  internal           = true
}

resource "dadispace_subnet" "app" {
  project_id       = dadispace_project.shop.id
  network_id       = dadispace_network.main.id
  region           = var.region
  catalog_revision = data.dadispace_network_catalog.net.revision
  name             = "app" # ipv4_cidr omitted: managed allocation
}

resource "dadispace_security_group" "web" {
  project_id       = dadispace_project.shop.id
  environment_id   = dadispace_environment.production.id
  region           = var.region
  catalog_revision = data.dadispace_network_catalog.net.revision
  name             = "web"
  rules = [{
    id        = "https"
    direction = "ingress"
    protocol  = "tcp"
    from_port = 443
    to_port   = 443
    cidr      = "0.0.0.0/0"
  }]
}

# --- Compute: AWS-style c1/m1/r1 types, cloud or lightweight class ----------

data "dadispace_compute_catalog" "compute" {
  project_id = dadispace_project.shop.id
  region     = var.region
}

locals {
  compute = jsondecode(data.dadispace_compute_catalog.compute.catalog_json)
  vm_type = one([
    for t in local.compute.machine_types : t.code
    if t.compute_class == "cloud" && t.display_name == "m1.large" && t.available
  ])
  vm_image = [
    for i in local.compute.images : i.uid
    if i.compute_class == "cloud" && i.distribution == "ubuntu" && i.available
  ][0]
}

ephemeral "dadispace_estimate" "vm" {
  project_id      = dadispace_project.shop.id
  region          = var.region
  space           = local.compute.pricing.space
  max_monthly_eur = var.max_monthly_eur
  items = [
    { resource_kind = local.compute.pricing.machine_resource_kind, offering_code = local.vm_type, count = 1 },
    { resource_kind = local.compute.pricing.root_disk_resource_kind, offering_code = local.compute.pricing.root_disk_offering_code, count = 40 },
  ]
}

resource "dadispace_compute_instance" "web" {
  project_id           = dadispace_project.shop.id
  environment_id       = dadispace_environment.production.id
  region               = var.region
  catalog_revision     = data.dadispace_compute_catalog.compute.revision
  name                 = "web-01"
  compute_class        = "cloud"
  machine_type         = local.vm_type
  image_id             = local.vm_image
  root_disk_mib        = 40 * 1024
  vpc_id               = dadispace_network.main.id
  subnet_id            = dadispace_subnet.app.id
  security_group_ids   = [dadispace_security_group.web.id]
  public_ipv4          = false
  estimate_receipt     = ephemeral.dadispace_estimate.vm.receipt
  estimate_option_code = ephemeral.dadispace_estimate.vm.selected_option_code
  deletion_protection  = true
}

# --- Managed PostgreSQL, highly available class -----------------------------

data "dadispace_database_catalog" "data" {
  project_id     = dadispace_project.shop.id
  environment_id = dadispace_environment.production.id
  region         = var.region
}

locals {
  databases = jsondecode(data.dadispace_database_catalog.data.catalog_json)
  postgres  = one([for e in local.databases.engines : e if e.engine == "postgres"])
  db_class  = one([for c in local.postgres.classes : c if c.code == "db.m1.medium-ha"])
}

resource "dadispace_managed_database" "orders" {
  project_id           = dadispace_project.shop.id
  environment_id       = dadispace_environment.production.id
  region               = var.region
  catalog_revision     = data.dadispace_database_catalog.data.revision
  estimate_receipt     = var.database_estimate_receipt
  estimate_option_code = var.database_estimate_option_code
  name                 = "orders"
  engine               = local.postgres.engine
  version              = local.databases.defaults.version
  class                = local.db_class.code
  instances            = local.db_class.instances
  storage_gib          = local.databases.defaults.storage_gib
  deletion_protection  = true
}

# --- Application from an immutable image ------------------------------------

data "dadispace_application_catalog" "apps" {
  project_id = dadispace_project.shop.id
  region     = var.region
}

locals {
  apps        = jsondecode(data.dadispace_application_catalog.apps.catalog_json)
  app_size    = one([for s in local.apps.sizes : s if s.code == "t1.micro"])
  app_profile = one([for p in local.apps.profiles : p if p.digest == local.app_size.profile_digest])
}

resource "dadispace_application" "storefront" {
  project_id       = dadispace_project.shop.id
  environment_id   = dadispace_environment.production.id
  region           = var.region
  name             = "storefront"
  display_name     = "Storefront"
  size_code        = local.app_size.code
  profile_code     = local.app_profile.code
  profile_revision = local.app_profile.revision
  profile_digest   = local.app_profile.digest
  source_type      = "image"
  image            = "registry.example.com/acme/storefront"
  digest           = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
  replicas         = 2
  ports = [{
    container_port = 8080
  }]
  environment = {
    DATABASE_HOST = dadispace_managed_database.orders.name
  }
}

output "storefront_id" {
  value = dadispace_application.storefront.id
}
