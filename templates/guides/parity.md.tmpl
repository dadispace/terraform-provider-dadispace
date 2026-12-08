---
page_title: "DadiSpace concepts and API parity"
description: |-
  Which DadiSpace resource families, catalogs and concepts the provider manages, and which are deliberately excluded.
---

# DadiSpace concepts and API parity

The provider is an adapter over the public DadiSpace API. Every public
resource family in the DadiSpace Resource Framework either has a provider
resource or an explicit, documented exclusion; a contract test fails the
build when a new family appears without one.

## Core concepts

- **Project** (`dadispace_project`): the global isolation, IAM and billing
  boundary. Projects are not regional.
- **Environment** (`dadispace_environment`): a global, ranked stage inside a
  Project (for example `staging`, `production`) with approval rules. Workloads
  join one at creation with `environment_id`; it is ownership, not a label.
  Networks and security groups are Project-wide and list the Environments
  that may use them.
- **Region**: every workload picks its own region (`data.dadispace_regions`).
- **Catalogs**: each Space publishes an immutable, revisioned regional catalog.
  Read it with the matching `*_catalog` data source, choose values from
  `catalog_json`, and pass `catalog_revision` to the mutation.
- **Types**: AWS-style families. Compute and Kubernetes nodes use `c1`
  (compute optimized), `m1` (general purpose) and `r1` (memory optimized) in
  sizes `medium` to `8xlarge`; Applications add burstable `t1.nano` and
  `t1.micro`; databases use `db.<family>.<size>` and caches
  `cache.<family>.<size>`, with a `-ha` suffix for highly available classes.
- **Compute class**: `cloud` (full virtual machine, broad OS support) or
  `lightweight` (lower-cost, signed Linux images). Machine type codes carry
  the class, for example `cloud-m1-large` and `lightweight-c1-medium`.
- **Price consent**: priced creates take a write-only receipt from the
  `dadispace_estimate` ephemeral resource; prices are never computed client-side.

## Resource families

State: **covered** (full create/read/update/delete/import), **partial**
(managed, with the listed gap), **excluded** (no Terraform resource, by design).

| Family | Provider | State | Notes |
| --- | --- | --- | --- |
| `workspace` (Project) | `dadispace_project` | covered | `data.dadispace_project`, `data.dadispace_projects`. |
| `environment` | `dadispace_environment` | covered | Global; referenced by `environment_id`. |
| `compute` | `dadispace_compute_instance` | covered | `compute_class`, catalog machine types, security groups, volumes, price consent. SSH keys are referenced by `ssh_key_id`; no SSH key resource yet. |
| `compute_launch_template` | `dadispace_compute_launch_template` | covered | |
| `compute_instance_group` | `dadispace_compute_instance_group` | covered | |
| `autoscaling_policy` | `dadispace_autoscaling_policy` | covered | Applications and instance groups. |
| `volume` | `dadispace_block_volume` | covered | Storage classes from `data.dadispace_storage_catalog`. |
| `backup` | `dadispace_volume_snapshot` | partial | Volume snapshots only; database backups and restores are API/dadictl operations. |
| `network` | `dadispace_network` | covered | Project-wide: limit use with `available_to`/`available_environment_ids` (networks take no `environment_id`). |
| `subnet` | `dadispace_subnet` | covered | |
| `route_table` | `dadispace_route_table` | covered | |
| `security_group` | `dadispace_security_group` | covered | Project-wide (`available_to`/`available_environment_ids`); attach at creation with `security_group_ids`. |
| `endpoint_service` | `dadispace_endpoint_service` | covered | |
| `private_endpoint` | `dadispace_private_endpoint` | covered | |
| `load_balancer` | `dadispace_load_balancer` | covered | |
| `route` | `dadispace_route` | covered | Application hostnames and paths. |
| `domain` | `dadispace_domain` | covered | Managed ACME certificates via `tls_mode`. |
| `dns_record` | `dadispace_dns_record` | covered | |
| `certificate` | `dadispace_certificate` | covered | Customer-supplied certificate; private key is write-only. |
| `app` | `dadispace_application` | partial | Image and Git builds, catalog sizes (`data.dadispace_application_catalog`), secrets, ports. The proxied/direct endpoint mode is not yet in the public API. |
| `git_repository` | `dadispace_git_repository` | covered | Source for Application builds from Git; credential is write-only. |
| `function` | `dadispace_function` | covered | Runtimes and classes from `data.dadispace_function_catalog`. Function source bundles are managed with dadictl. |
| `container` (Kubernetes) | `dadispace_kubernetes_cluster` | covered | |
| `database` | `dadispace_managed_database` | partial | PostgreSQL, MongoDB and Redis caches, including `-ha` classes. Application bindings, backups and restores are operations, not resources. |
| `registry` | `dadispace_registry_credential` | covered | External registry pull credentials. The Project image registry needs no resource (`dadictl registry login`). |
| `runner` | `dadispace_runner` | covered | Enrollment tokens never enter state. |
| `secret` | `dadispace_secret` | covered | Write-only values. |
| `observe_dashboard` | `dadispace_observe_dashboard` | covered | |
| `alert_rule` | `dadispace_alert_rule` | covered | |
| `slo` | `dadispace_slo` | covered | |
| `notification` | `dadispace_notification_channel` | covered | Webhook URLs and bot tokens are write-only. |
| `pipeline` | none | excluded | Deferred: pipeline definitions are versioned in Git and triggered by DevOpsSpace. |
| `gitops` | none | excluded | Deferred: Git reconciliation is an alternative declarative adapter. |
| `maintenance` | none | excluded | Deferred: maintenance windows are operational schedules. |
| `audit` | none | excluded | Read-only audit log. |
| `iam_audit` | none | excluded | Read-only organization audit log. |
| `event` | none | excluded | Read-only event stream. |
| `incident` | none | excluded | Runtime record opened by alert evaluation. |
| `observe` | none | excluded | Read-only overview. |
| `operation` | none | excluded | Asynchronous operation record. |
| `release` | none | excluded | Deployment record produced by Applications. |
| `security_event` | none | excluded | Read-only security record. |
| `member` | none | excluded | No public customer API; manage membership in the Console or with dadictl. |
| `infrastructure` | none | excluded | No public customer API. |
| `telemetry` | none | excluded | No public customer API. |
| `nat_gateway` | none | excluded | No public customer API; provided by the network foundation. |
| `network_peering` | none | excluded | No public customer API. |
| `waf_policy` | none | excluded | No public customer API. |

## Catalogs and lookups

| Concept | Data source |
| --- | --- |
| Regions | `dadispace_regions` |
| Compute machine types, images, classes | `dadispace_compute_catalog`, `dadispace_machine_types`, `dadispace_images` |
| Kubernetes versions and node types | `dadispace_kubernetes_catalog` |
| Database and cache engines, classes | `dadispace_database_catalog` |
| Storage classes | `dadispace_storage_catalog`, `dadispace_storage_classes` |
| Network and load balancer capabilities | `dadispace_network_catalog`, `dadispace_load_balancer_catalog` |
| Application profiles and sizes | `dadispace_application_catalog` |
| Function runtimes and classes | `dadispace_function_catalog` |
| Price consent | `dadispace_estimate` (ephemeral) |

## Not yet available in the public API

Object storage buckets and the Application proxied/direct endpoint mode have
no public customer API yet; the provider will add them when the API ships.
