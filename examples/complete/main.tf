# SPDX-FileCopyrightText: 2026 DadiSpace
# SPDX-License-Identifier: MPL-2.0
terraform {
  required_version = ">= 1.8.0"
  required_providers {
    dadispace = {
      source  = "dadispace/dadispace"
      version = "~> 0.1"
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

provider "dadispace" {
  # DADISPACE_ENDPOINT and DADISPACE_TOKEN remain outside configuration/state.
  default_organization = var.organization_id
}

resource "dadispace_project" "example" {
  name         = "terraform-example"
  display_name = "Terraform example"
}

data "dadispace_machine_types" "available" {
  region = var.region
}

data "dadispace_images" "available" {
  region = var.region
}

resource "dadispace_compute_instance" "example" {
  project_id   = dadispace_project.example.id
  name         = "private-vm"
  display_name = "Private VM"
  region       = var.region
  machine_type = data.dadispace_machine_types.available.items[0].code
  image_id     = data.dadispace_images.available.items[0].id
  root_disk_mib = max(
    data.dadispace_images.available.items[0].min_disk_mib,
    data.dadispace_images.available.items[0].min_disk_gib * 1024,
  )
  public_ipv4         = false
  deletion_protection = true
}
