# DadiSpace Terraform Provider

> **Beta (0.x, pre-1.0).** Resource schemas may change between minor versions;
> pin `version = "~> 0.1"` and review the changelog before upgrading.

Terraform Plugin Framework provider for the DadiSpace customer cloud API. The
provider contract is expressed entirely in DadiSpace concepts:
Projects, Spaces, regions, managed resource classes, and stable resource IDs.
Infrastructure drivers and credentials never enter customer configuration or
state.

This directory is the complete provider release unit: `main.go` is wiring,
`internal/` owns the public-API adapter, `docs/` and `examples/` are generated
customer contracts, `.github/` is retained as the exported public-repository
workflow source, and `component.yaml` binds release, export, qualification and
rollback. The provider must not import control-plane internals or receive
provider, database, SSH or private-network authority.

The canonical provider address is:

```text
dadispace/dadispace
```

Released versions are installed from the public HashiCorp Terraform Registry;
OpenTofu consumes the same registry protocol and signed release artifacts. A
version is available only after it appears in the public Registry and its
checksum signature verifies against the published DadiSpace release key.

## Current provider surface

Resources:

- Projects, global Project Environments, and Project Space configuration
- ComputeSpace instances
- ContainerSpace Kubernetes clusters
- DataSpace managed databases
- StorageSpace block volumes
- NetworkSpace networks and customer-managed application traffic routes
- LoadBalancerSpace Layer 4 and Layer 7 endpoints
- AppSpace applications
- SecuritySpace secrets

Data sources:

- Regions, ComputeSpace images and machine types, and StorageSpace classes
- Projects and Project Space configuration
- Existing compute instances, Kubernetes clusters, managed databases, block
  volumes, networks, load balancers, applications, and legacy routes
- Secret metadata; plaintext secret material is never read back

Resource implementations include import, refresh-based drift detection,
asynchronous operation polling, stable idempotency keys, resource timeouts,
sensitive and write-only fields, and schema migrations. Refer to generated
pages under [`docs/`](docs/) for the authoritative schema.

The launch resources (`dadispace_project`, `dadispace_application`,
`dadispace_network`, and `dadispace_secret`) call the same public
`cloud.dadispace.com/v1` validators as YAML plan/apply. Application
`secret_bindings` store only Project Secret names; plaintext never enters
refresh or imported state. When both are configured, `digest` is the
authoritative immutable application revision and `tag` is provenance only.
`dadispace_project` uses the organization-scoped canonical Project bootstrap
endpoint for dry-run, apply, refresh, import, and deletion; it does not mutate
the legacy `/workspaces` CRUD API. Import it as `ORGANIZATION_ID/PROJECT_UID`.

## Requirements

- Go 1.26.8 for provider development
- Terraform 1.11 or newer, or an OpenTofu version that supports the provider's
  protocol and write-only resource attributes
- A DadiSpace endpoint and scoped personal or service-account token

## Provider configuration

This source remains beta. New Environment support is source-tested, not a claim
of a published or live-qualified provider release. Use only an explicitly
published beta artifact and verify its signature.

Environments have no region. Set `environment_id` independently from `region`
when creating supported App, Compute, Kubernetes, database, volume, network, or
security-group resources. Omission preserves imported or existing ownership.
The provider rejects reassignment rather than replacing a workload. Legacy
resources stay Unassigned; labels do not assign ownership.

`dadispace_environment` and its lookup expose only the public Environment
metadata contract. Required approvals govern promotion. Environment protection,
runtime policies and defaults are not currently fields on that public API.
HCL/YAML conversion supports Environment metadata but explicitly rejects an
unresolved Git-source name/ID association instead of silently dropping it.

DataSpace engine/version/class choices come from `dadispace_database_catalog`;
the provider does not publish additional engines. Native database creation
requires caller-approved `estimate_receipt` and `estimate_option_code`
through native write-only fields. See the [database consent guide](docs/guides/database-consent.md)
for the human-approved public estimate workflow and ephemeral inputs. Reads,
imports, deletion, and existing-resource metadata updates do not require a
receipt. Exact-release live qualification remains separate from source tests.

```hcl
terraform {
  required_providers {
    dadispace = {
      source  = "dadispace/dadispace"
      version = "~> 0.1"
    }
  }
}

provider "dadispace" {
  default_organization = var.organization_id
  default_project      = var.project_id
}
```

Prefer environment variables rather than committing credentials:

```shell
export DADISPACE_ENDPOINT="https://api.example.dadispace.cloud"
export DADISPACE_TOKEN="..."
export DADISPACE_ORGANIZATION="organization-uid"
export DADISPACE_PROJECT="project-uid"
```

API-key plaintext and any provider field marked sensitive can still be present
in Terraform state. Use encrypted remote state with tightly restricted access.

## Development and generated documentation

```shell
make test
make build
make generate
make generated-check
```

`make generate` uses the exact `terraform-plugin-docs` version in
[`tools/go.mod`](tools/go.mod). CI runs generation with a pinned Terraform
version and fails on changed or newly generated files, so committed docs cannot
silently drift from the implemented provider schema.

## Real acceptance tests

Acceptance tests create, update, import, read, and destroy actual DadiSpace
resources. They are not mock-server tests.

```shell
export DADISPACE_ENDPOINT="https://api.acceptance.dadispace.cloud"
export DADISPACE_TOKEN="..."
export DADISPACE_PROJECT="optional-existing-project-uid"
export DADISPACE_ACC_REGIONAL=1
export DADISPACE_ACC_REGION="lab-west"
export DADISPACE_ACC_KUBERNETES_VERSION="v1.35.0"
export DADISPACE_ACC_KUBERNETES_MACHINE_TYPE="standard-2"
make testacc
```

Never target a production Project. The scheduled/manual GitHub workflow uses
the protected `dadispace-acceptance` environment and first verifies that the
configured real acceptance region, machine types, and images are admitted.
Configure the corresponding protected environment variables as
`DADISPACE_REGION`, `DADISPACE_KUBERNETES_VERSION`, and
`DADISPACE_KUBERNETES_MACHINE_TYPE`.

## Installation and releases

- [Release and signing operations](docs/guides/releasing.md)

Releases are SemVer tags. The protected release workflow builds immutable
cross-platform zip archives, creates SPDX JSON SBOMs, checksums the release,
signs the checksum file with DadiSpace GPG material, installs the produced
provider with both Terraform and OpenTofu, and only then creates one immutable
public GitHub release for Registry ingestion. Existing tags and release assets
are never replaced.

## License

The monorepo copy remains governed by its repository license. Public provider
source export fails closed until an independently reviewed public license and
its exact digest are supplied; the exported repository carries that approved
license in [LICENSE](LICENSE).
