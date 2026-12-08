---
page_title: "Managed database estimate consent"
description: |-
  Supply explicitly approved database pricing consent without retaining signed receipts.
---

# Managed database estimate consent

Native database creation requires a current, explicitly approved public estimate.
The provider forwards the receipt; it never calculates prices, signs receipts,
chooses a commercial option, or calls a human-only endpoint using a service account.
This beta adapter still requires exact-release live qualification before admission.

## Approve the exact configuration

1. Select an existing authorized Project, its global Environment, and a resource
   region. Read the public DataSpace catalog for that same context. Use its current
   engine, version, class, instance count, storage size, and catalog revision;
   provider code does not admit additional engines.
2. An authorized human uses
   `POST /api/v1/organizations/{organization}/billing/estimates`.
   Send the Project's public numeric `project_id`, selected `region`,
   `space` from catalog pricing, and two `items`: the catalog's
   `node_resource_kind` with class as `offering_code` and instance count,
   and `storage_resource_kind` with the same class and storage GiB count.
   Review the returned choices and explicitly select `option_code`.
3. Obtain an available, orderable estimate for that option. Supply its
   `consent.receipt` and `consent.option_code` together. The server binds
   consent to the exact Organization, Project, region, Space, quantities,
   commercial option, pricing version, and expiry.
4. Inject the pair at apply time through protected automation inputs such as
   `TF_VAR_database_estimate_receipt` and
   `TF_VAR_database_estimate_option_code`. Do not put receipt values in HCL,
   committed variable files, shell history, screenshots, or logs.

The estimate endpoint intentionally requires a human principal. A service account
may receive human-approved consent through an authorized workflow, but it must
still have the normal resource-create permissions. The provider grants no
additional authority and does not bypass either requirement.

## Terraform and OpenTofu

Use Terraform 1.11 or newer, or an OpenTofu release verified to support both
ephemeral variables and native write-only resource attributes. There is no
ordinary sensitive-state fallback.

Both `estimate_receipt` and `estimate_option_code` are native write-only
attributes. Declare their input variables with `ephemeral = true`;
the receipt variable should also be `sensitive = true`. The resource example
includes these declarations in its adjacent `variables.tf`.

The fields are optional in configuration so refresh, import, deletion, and
existing-resource metadata updates remain usable without consent. Creation
fails before its HTTP mutation if either value is absent. Never reuse these
inputs as outputs. Native receipt fields are omitted from lookup data sources,
API readback state, imports, and canonical YAML conversion.

HCL exported from InfraSpace declares per-database ephemeral consent variables.
It does not export a receipt or reuse a canonical YAML plan receipt as a native
database estimate receipt.

## Expiry, replay, and recovery

The server validates signatures, scope, current prices, and expiry. A stale or
expired estimate returns a conflict: obtain and review a fresh estimate instead
of repeatedly submitting stale consent. Authorization failures require the
normal IAM workflow; the provider does not request broader credentials.

Transport retries use the identical body and idempotency key. Do not edit the
receipt or selection during an in-flight operation. If creation may have
completed despite a lost response, inspect the public operation and database
before retrying; import an existing database as `PROJECT_UID/DATABASE_UID`
instead of attempting another create.

The live acceptance fixture requires an existing disposable authorized Project
and Environment, explicit region, and externally supplied ephemeral consent.
It must not be run as a substitute for human price approval.
