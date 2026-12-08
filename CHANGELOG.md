<!-- SPDX-FileCopyrightText: 2026 DadiSpace -->
<!-- SPDX-License-Identifier: MPL-2.0 -->

# Changelog

All user-visible provider changes are recorded here. Releases follow Semantic
Versioning and never reuse a published tag or asset name.

## 0.2.1 (2026-12-08)

- `dadispace_application`: forward the caller-approved `estimate_receipt` and
  `estimate_option_code` to the deployment request. Managed-cloud admission
  prices every deployment, so applications created or updated without it
  failed at deploy.
- The complete example (`examples/complete`) is sized by variables, takes a
  server price estimate for every priced resource, and builds its
  Application from Git; it is applied weekly against production.

## 0.2.0 (2026-12-08)

Beta. Aligns the provider with current DadiSpace concepts; see the new
"DadiSpace concepts and API parity" guide.

- New resources: `dadispace_function`, `dadispace_certificate`,
  `dadispace_git_repository`, `dadispace_registry_credential`,
  `dadispace_runner`, `dadispace_alert_rule`, `dadispace_slo` and
  `dadispace_notification_channel`. Credentials, private keys, webhook URLs
  and bot tokens are write-only and never stored in state.
- New data sources: `dadispace_function_catalog`,
  `dadispace_application_catalog` (AppSpace profiles and `t1`/`c1`/`m1`/`r1`
  sizes) and `dadispace_function`.
- `dadispace_compute_instance`: add `compute_class` (`cloud` or
  `lightweight`), `capacity_model`, `commercial_reservation_id`,
  `initial_power_state`, `security_group_ids`, and computed
  `private_hostname`/`public_hostname`.
- `dadispace_application`: add `security_group_ids`.
- `dadispace_machine_types` and `dadispace_images` expose `compute_class`.
- Examples now create a `dadispace_environment` and pass `environment_id`,
  select AWS-style catalog types, show cloud and lightweight Compute, and
  include a complete Project -> Environment -> network -> instance + database
  + Application example. Every example is checked with `terraform validate`
  in CI.

## 0.1.2 (2026-12-08)

- First version published on the Terraform Registry. Release packaging now
  follows HashiCorp's provider scaffolding (Registry-recommended platform
  matrix, `SHA256SUMS` of zips + manifest only, binary signature); SBOM and
  public-key release assets are dropped. No provider behavior change.

## 0.1.1 (2026-12-08)

- Release packaging: `SHA256SUMS` lists only the provider archives and the
  registry manifest, as the Terraform Registry requires. SBOMs and the release
  public key remain separate release assets. No provider behavior change.

## 0.1.0 (2026-12-08)

First public release, published on the Terraform Registry as **Beta**
(0.x, pre-1.0): schemas may still change between minor versions.

- Add the `dadispace_estimate` ephemeral resource: a signed price consent with a
  `max_monthly_eur` ceiling that never enters plan or state, and names the
  choices when a price has several commercial options.
- Applications, Compute instances, Kubernetes clusters, block volumes and load
  balancers accept write-only `estimate_receipt`/`estimate_option_code`, so
  priced creates and capacity changes pass managed-cloud admission. Applications
  also accept `profile_*` and `size_code`; the copies on Compute are deprecated.

- Beta: native managed database creation accepts explicitly approved estimate
  receipts and options through config-only write-only fields, never stored state.
- Reject missing consent before native create, preserve exact transport retries,
  and redact echoed receipt text from create diagnostics.
- Export ephemeral per-database HCL consent variables; exclude transport consent
  from canonical YAML import. No automatic human approval or IAM bypass is added.

- Beta: add global Project Environment CRUD/import/lookup and metadata HCL/YAML conversion.
- Add nullable creation-time Environment ownership independently of regional placement.
  Imported state is preserved; reassignment errors never automatically replace resources.
- Add Environment-scoped DataSpace/ContainerSpace catalog reads and explicit-null ownership refresh.
- Compatibility: additive fields retain schema version 2 and existing version 0/1 upgrade paths.
  No stable release or live lifecycle qualification is claimed by these source changes.

- Prepare deterministic public-source export and public Registry distribution.
- Keep provider validation aligned with `cloud.dadispace.com/v1` launch intent.

Each release entry must name compatibility changes, state migrations,
deprecations, security fixes, and the minimum supported Terraform and OpenTofu
versions. An empty category is written as “None”; it is never omitted.
