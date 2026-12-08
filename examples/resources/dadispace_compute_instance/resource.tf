# Workloads belong to a global Project Environment; each workload picks its region.
resource "dadispace_environment" "production" {
  project_id = var.project_id
  name       = "production"
  type       = "production"
}

data "dadispace_compute_catalog" "selected" {
  project_id = var.project_id
  region     = var.region
}

locals {
  compute = jsondecode(data.dadispace_compute_catalog.selected.catalog_json)

  # Machine types follow AWS-style families: c1 (compute optimized),
  # m1 (general purpose) and r1 (memory optimized), in sizes medium..8xlarge.
  # Codes are "<compute_class>-<family>-<size>", displayed as "m1.large".
  # compute_class "cloud" is a full virtual machine; "lightweight" is a
  # lower-cost class limited to signed Linux images.
  cloud_type = one([
    for t in local.compute.machine_types : t.code
    if t.compute_class == "cloud" && t.display_name == "m1.large" && t.available
  ])
  lightweight_type = one([
    for t in local.compute.machine_types : t.code
    if t.compute_class == "lightweight" && t.display_name == "c1.medium" && t.available
  ])
  cloud_image = [
    for i in local.compute.images : i
    if i.compute_class == "cloud" && i.distribution == "ubuntu" && i.available
  ][0]
  lightweight_image = [
    for i in local.compute.images : i
    if i.compute_class == "lightweight" && i.distribution == "ubuntu" && i.available
  ][0]
}

# Price consent for one priced create; the receipt is write-only and never stored.
ephemeral "dadispace_estimate" "web" {
  project_id      = var.project_id
  region          = var.region
  space           = local.compute.pricing.space
  max_monthly_eur = "80"
  option_code     = "payg" # on demand; "reserved" uses a reservation
  items = [
    { resource_kind = local.compute.pricing.machine_resource_kind, offering_code = local.cloud_type, count = 1 },
    { resource_kind = local.compute.pricing.root_disk_resource_kind, offering_code = local.compute.pricing.root_disk_offering_code, count = 40 },
  ]
}

resource "dadispace_compute_instance" "web" {
  project_id           = var.project_id
  environment_id       = dadispace_environment.production.id
  region               = var.region
  catalog_revision     = data.dadispace_compute_catalog.selected.revision
  name                 = "web-01"
  display_name         = "Web server"
  compute_class        = "cloud"
  machine_type         = local.cloud_type
  image_id             = local.cloud_image.uid
  root_disk_mib        = 40 * 1024
  security_group_ids   = local.compute.defaults.security_group_ids
  estimate_receipt     = ephemeral.dadispace_estimate.web.receipt
  estimate_option_code = ephemeral.dadispace_estimate.web.selected_option_code
  labels = {
    service = "web"
    team    = "platform"
  }
  deletion_protection = true
}

ephemeral "dadispace_estimate" "worker" {
  project_id      = var.project_id
  region          = var.region
  space           = local.compute.pricing.space
  max_monthly_eur = "20"
  option_code     = "payg"
  items = [
    { resource_kind = local.compute.pricing.machine_resource_kind, offering_code = local.lightweight_type, count = 1 },
    { resource_kind = local.compute.pricing.root_disk_resource_kind, offering_code = local.compute.pricing.root_disk_offering_code, count = 20 },
  ]
}

resource "dadispace_compute_instance" "worker" {
  project_id           = var.project_id
  environment_id       = dadispace_environment.production.id
  region               = var.region
  catalog_revision     = data.dadispace_compute_catalog.selected.revision
  name                 = "worker-01"
  compute_class        = "lightweight"
  machine_type         = local.lightweight_type
  image_id             = local.lightweight_image.uid
  root_disk_mib        = 20 * 1024
  security_group_ids   = local.compute.defaults.security_group_ids
  estimate_receipt     = ephemeral.dadispace_estimate.worker.receipt
  estimate_option_code = ephemeral.dadispace_estimate.worker.selected_option_code
  labels = {
    service = "queue-worker"
  }
}
