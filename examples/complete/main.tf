# SPDX-FileCopyrightText: 2026 DadiSpace
# SPDX-License-Identifier: MPL-2.0
#
# Complete DadiSpace stack: Project -> Environment -> private network ->
# Compute instance + managed PostgreSQL + Application built from Git, all
# owned by one Environment and sized from the regional catalogs. Every priced
# resource carries a server-signed price consent capped by max_monthly_eur.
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

variable "project_name" {
  type        = string
  description = "Name of the Project to create."
  default     = "shop"
}

variable "max_monthly_eur" {
  type        = string
  description = "Highest accepted published monthly price per priced resource."
  default     = "100"
}

variable "compute_class" {
  type        = string
  description = "Compute class: cloud or lightweight; empty selects the class of the smallest available type."
  default     = "cloud"
}

variable "compute_type" {
  type        = string
  description = "Compute type as displayed in the catalog (c1, m1 or r1 family, e.g. m1.large); empty selects the smallest available."
  default     = "m1.large"
}

variable "database_class" {
  type        = string
  description = "PostgreSQL class, e.g. db.t1.nano or db.m1.medium-ha (highly available); empty selects the smallest available."
  default     = "db.m1.medium-ha"
}

variable "app_size" {
  type        = string
  description = "Application size: t1.nano, t1.micro, c1.*, m1.* or r1.*; empty selects the smallest available."
  default     = "t1.micro"
}

variable "pricing_option" {
  type        = string
  description = "Commercial option for every price estimate: payg (on demand) or reserved."
  default     = "payg"
}

variable "deletion_protection" {
  type        = bool
  description = "Protect the instance and database from deletion."
  default     = true
}

provider "dadispace" {
  # DADISPACE_ENDPOINT and DADISPACE_TOKEN stay outside configuration and state.
  default_organization = var.organization_id
}

# --- Project and Environment (both global) ---------------------------------

resource "dadispace_project" "shop" {
  name         = var.project_name
  display_name = "Shop"
  # Prepare the Project network foundation (default network and access
  # policy) that Applications and Compute use in this region.
  create_default_network = true
  initial_network_region = var.region
}

resource "dadispace_environment" "production" {
  project_id = dadispace_project.shop.id
  name       = "production"
  type       = "production"
  rank       = 20
}

# --- Private network --------------------------------------------------------

data "dadispace_network_catalog" "net" {
  project_id = dadispace_project.shop.id
  region     = var.region
}

# Networks are Project-wide; available_environment_ids limits which
# Environments may place workloads on them.
resource "dadispace_network" "main" {
  project_id                = dadispace_project.shop.id
  available_to              = "selected"
  available_environment_ids = [dadispace_environment.production.id]
  region                    = var.region
  catalog_revision          = data.dadispace_network_catalog.net.revision
  name                      = "main"
  address_allocation        = "automatic"
  internal                  = true
}

resource "dadispace_subnet" "app" {
  project_id       = dadispace_project.shop.id
  network_id       = dadispace_network.main.id
  region           = var.region
  catalog_revision = data.dadispace_network_catalog.net.revision
  name             = "app" # ipv4_cidr omitted: managed allocation
}

resource "dadispace_security_group" "web" {
  project_id                = dadispace_project.shop.id
  available_to              = "selected"
  available_environment_ids = [dadispace_environment.production.id]
  region                    = var.region
  catalog_revision          = data.dadispace_network_catalog.net.revision
  name                      = "web"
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
  # The catalog revision covers the Project's security groups; read it after
  # they exist so the instance is created against the current revision.
  depends_on = [dadispace_security_group.web, dadispace_subnet.app]
}

locals {
  compute = jsondecode(data.dadispace_compute_catalog.compute.catalog_json)
  # Orderable types matching the selectors, smallest first (vCPUs, memory).
  available_compute_types = [
    for key in sort([
      for t in local.compute.machine_types : format("%06d/%09d/%s", t.vcpus, t.memory_mib, t.code)
      if t.available && contains(["", t.compute_class], var.compute_class) && contains(["", t.display_name], var.compute_type)
    ]) : one([for t in local.compute.machine_types : t if t.code == split("/", key)[2]])
  ]
  vm_type = local.available_compute_types[0]
  available_compute_images = [
    for i in local.compute.images : i
    if i.available && i.compute_class == local.vm_type.compute_class && i.architecture == local.vm_type.architecture
  ]
  vm_image    = local.available_compute_images[0]
  vm_disk_mib = max(coalesce(local.vm_image.default_disk_mib, 0), coalesce(local.vm_image.min_disk_mib, 0), coalesce(local.compute.constraints.root_disk_min_mib, 10240))
}

ephemeral "dadispace_estimate" "vm" {
  project_id      = dadispace_project.shop.id
  region          = var.region
  space           = local.compute.pricing.space
  max_monthly_eur = var.max_monthly_eur
  option_code     = var.pricing_option
  items = [
    { resource_kind = local.compute.pricing.machine_resource_kind, offering_code = local.vm_type.code, count = 1 },
    {
      resource_kind = local.compute.pricing.root_disk_resource_kind
      offering_code = local.compute.pricing.root_disk_offering_code
      count         = ceil(local.vm_disk_mib / local.compute.pricing.root_disk_offering_unit_mib)
    },
  ]
}

resource "dadispace_compute_instance" "web" {
  project_id           = dadispace_project.shop.id
  environment_id       = dadispace_environment.production.id
  region               = var.region
  catalog_revision     = data.dadispace_compute_catalog.compute.revision
  name                 = "web-01"
  compute_class        = local.vm_type.compute_class
  machine_type         = local.vm_type.code
  image_id             = local.vm_image.uid
  root_disk_mib        = local.vm_disk_mib
  vpc_id               = dadispace_network.main.id
  subnet_id            = dadispace_subnet.app.id
  security_group_ids   = [dadispace_security_group.web.id]
  public_ipv4          = false
  estimate_receipt     = ephemeral.dadispace_estimate.vm.receipt
  estimate_option_code = ephemeral.dadispace_estimate.vm.selected_option_code
  deletion_protection  = var.deletion_protection
}

# --- Managed PostgreSQL ------------------------------------------------------

data "dadispace_database_catalog" "data" {
  project_id     = dadispace_project.shop.id
  environment_id = dadispace_environment.production.id
  region         = var.region
}

locals {
  databases      = jsondecode(data.dadispace_database_catalog.data.catalog_json)
  postgres       = one([for e in local.databases.engines : e if e.engine == "postgres"])
  unavailable_db = [for c in try(local.databases.unavailable_classes, []) : c.code]
  available_database_classes = [
    for key in sort([
      for c in local.postgres.classes : format("%08d/%09d/%s", c.cpu_millicores, c.memory_mib, c.code)
      if contains(["", c.code], var.database_class) && !contains(local.unavailable_db, c.code)
    ]) : one([for c in local.postgres.classes : c if c.code == split("/", key)[2]])
  ]
  db_class    = local.available_database_classes[0]
  db_version  = [for v in local.postgres.versions : v.version if v.status == "supported"][0]
  db_storage  = max(coalesce(local.databases.defaults.storage_gib, 1), coalesce(local.databases.constraints.storage_min_gib, 1))
  db_copies   = max(1, coalesce(local.db_class.storage_copies, 1))
  db_mode     = local.db_copies > 1 ? "ha" : "single"
  db_offering = "postgres:${local.db_class.code}"
}

ephemeral "dadispace_estimate" "db" {
  project_id      = dadispace_project.shop.id
  region          = var.region
  space           = local.databases.pricing.space
  max_monthly_eur = var.max_monthly_eur
  option_code     = var.pricing_option
  items = [
    {
      resource_kind = local.databases.pricing.node_resource_kind, offering_code = local.db_offering, count = local.db_class.instances
      engine        = "postgres", class_code = local.db_class.code, deployment_mode = local.db_mode, topology_role = "node"
    },
    {
      resource_kind = local.databases.pricing.storage_resource_kind, offering_code = local.db_offering, count = local.db_storage * local.db_copies
      engine        = "postgres", class_code = local.db_class.code, deployment_mode = local.db_mode, topology_role = "storage"
    },
  ]
}

resource "dadispace_managed_database" "orders" {
  project_id           = dadispace_project.shop.id
  environment_id       = dadispace_environment.production.id
  region               = var.region
  catalog_revision     = data.dadispace_database_catalog.data.revision
  estimate_receipt     = ephemeral.dadispace_estimate.db.receipt
  estimate_option_code = ephemeral.dadispace_estimate.db.selected_option_code
  name                 = "orders"
  engine               = "postgres"
  version              = local.db_version
  class                = local.db_class.code
  instances            = local.db_class.instances
  storage_gib          = local.db_storage
  deletion_protection  = var.deletion_protection
}

# --- Application built from Git with a managed Dockerfile build -------------

data "dadispace_application_catalog" "apps" {
  project_id = dadispace_project.shop.id
  region     = var.region
}

locals {
  apps = jsondecode(data.dadispace_application_catalog.apps.catalog_json)
  available_app_sizes = [
    for key in sort([
      for s in local.apps.sizes : format("%012d/%015d/%s", s.nano_cpus_per_replica, s.memory_bytes_per_replica, s.code)
      if contains(["", s.code], var.app_size)
    ]) : one([for s in local.apps.sizes : s if s.code == split("/", key)[2]])
  ]
  app_size    = local.available_app_sizes[0]
  app_profile = one([for p in local.apps.profiles : p if p.digest == local.app_size.profile_digest])
}

ephemeral "dadispace_estimate" "app" {
  project_id      = dadispace_project.shop.id
  region          = var.region
  space           = "appspace"
  max_monthly_eur = var.max_monthly_eur
  option_code     = var.pricing_option
  items = [
    { resource_kind = "application_cpu", offering_code = "millicore", count = ceil(local.app_size.nano_cpus_per_replica / 1000000) },
    { resource_kind = "application_memory", offering_code = "mib", count = ceil(local.app_size.memory_bytes_per_replica / 1048576) },
  ]
}

resource "dadispace_application" "storefront" {
  project_id            = dadispace_project.shop.id
  environment_id        = dadispace_environment.production.id
  region                = var.region
  name                  = "storefront"
  display_name          = "Storefront"
  size_code             = local.app_size.code
  profile_code          = local.app_profile.code
  profile_revision      = local.app_profile.revision
  profile_digest        = local.app_profile.digest
  nano_cpus             = local.app_size.nano_cpus_per_replica
  memory_bytes          = local.app_size.memory_bytes_per_replica
  source_type           = "git"
  git_repo              = "https://github.com/docker/welcome-to-docker"
  git_ref               = "main"
  build_method          = "dockerfile"
  replicas              = 1
  healthcheck_type      = "http"
  healthcheck_http_path = "/"
  healthcheck_port      = 3000
  ports = [{
    name           = "http"
    container_port = 3000
    protocol       = "tcp"
    scheme         = "http"
  }]
  environment = {
    DATABASE_NAME = dadispace_managed_database.orders.name
  }
  estimate_receipt     = ephemeral.dadispace_estimate.app.receipt
  estimate_option_code = ephemeral.dadispace_estimate.app.selected_option_code
}

output "project_id" {
  value = dadispace_project.shop.id
}

output "sizes" {
  value = {
    compute_instance = "${local.vm_type.compute_class} ${local.vm_type.display_name}"
    managed_database = local.db_class.code
    application      = local.app_size.code
  }
}

output "statuses" {
  value = {
    compute_instance = dadispace_compute_instance.web.status
    managed_database = dadispace_managed_database.orders.status
    application      = dadispace_application.storefront.status
  }
}
