---
page_title: "Provider release operations"
description: |-
  Operate signed, versioned DadiSpace provider releases.
---

# Provider release operations

Only maintainers authorized for the protected `provider-release` GitHub
environment can release this provider.

## Protected configuration

Release signing key: RSA 4096, fingerprint
`27A4 EB08 B613 7731 4CF6 6E8E FC92 D1EB 99B5 981A`. Its public half is
`release-keys/dadispace-provider-release.asc` and is registered for the
`dadispace` namespace in the Terraform Registry. The earlier key
`DB89 AE67 CF51 9F62 A004 8E40 883D 81C0 DE4F 1214` is superseded and signs no
published release.

Source of truth for the private key: the platform Vault KV path
`release/terraform-provider/gpg` (fields `private_key`, `passphrase`,
`fingerprint`), readable only by the release-tooling policy. Until that Vault
is unsealed and the key is written there, the interim custody copy is the
operator directory `.dadispace/secrets/terraform-provider-release/` (0700/0600)
on the release workstation. Treat every other copy as a deployment copy.

The `provider-release` GitHub environment holds the deployment copy:

- secret `PROVIDER_RELEASE_GPG_PRIVATE_KEY`: armored private key
- secret `PROVIDER_RELEASE_GPG_PASSPHRASE`: its passphrase
- variable `PROVIDER_RELEASE_GPG_FINGERPRINT`: full fingerprint

The workflow imports the key with `--pinentry-mode loopback` and GoReleaser
signs `SHA256SUMS` in batch mode, reading the passphrase from stdin.
Require environment approval and restrict tag creation to release maintainers.

Re-sync GitHub from the source of truth without printing values:

```shell
vault kv get -field=private_key release/terraform-provider/gpg |
  gh secret set PROVIDER_RELEASE_GPG_PRIVATE_KEY --env provider-release
vault kv get -field=passphrase release/terraform-provider/gpg |
  gh secret set PROVIDER_RELEASE_GPG_PASSPHRASE --env provider-release
gh variable set PROVIDER_RELEASE_GPG_FINGERPRINT --env provider-release \
  --body "$(vault kv get -field=fingerprint release/terraform-provider/gpg)"
```

Rotate: generate a new RSA 4096 key with a random passphrase, write it to the
Vault path, add its public key to the Registry namespace *before* removing the
old one, replace `release-keys/dadispace-provider-release.asc` and the
fingerprint in this guide, re-sync GitHub as above, then release a new SemVer
version. Never re-sign an existing version. Remove a compromised key from the
Registry immediately and document the revocation.

The independent `dadispace-acceptance` environment contains:

- secret `DADISPACE_ENDPOINT`
- secret `DADISPACE_TOKEN`
- optional variable `DADISPACE_PROJECT`

That token must be scoped to an isolated acceptance tenant with quotas and
automatic cost/age alerts. It must not have platform-administrator rights.

Real acceptance jobs use the `self-hosted` and `dadispace-acceptance` runner
labels because the acceptance control plane is private. Attach the custom
label only to a hardened, dedicated worker with network access to that control
plane. Prefer an ephemeral runner for a release, clear its work directory after
the job, and never place ordinary repository jobs on it. The worker does not
need platform credentials; GitHub exposes the tenant-scoped token only while
the protected acceptance job is running.

## Release policy

`.goreleaser.yml` and `.github/workflows/release.yml` follow HashiCorp's
`terraform-provider-scaffolding-framework` templates. The only deltas are the
protected `provider-release` environment, the DadiSpace secret names, no
source-mutating `go mod tidy` hook, and a post-publish run of
`scripts/validate-registry-release.sh`.

1. Merge only after unit, race, lint, build, and generated-documentation checks
   pass.
2. Build a local snapshot with the release key and validate it before tagging:
   `goreleaser release --snapshot --clean` then
   `./scripts/validate-registry-release.sh dist`.
3. Choose the next canonical SemVer tag (`vX.Y.Z`); never move or reuse a
   tag, even one whose Registry ingestion failed.
4. Push the tag. The workflow builds, signs, publishes the GitHub release, and
   re-validates it; the Terraform Registry ingests it through the namespace's
   GitHub webhook (use **Resync** in the HCP Terraform public namespace only if
   it does not).

## Artifact contract

For version `1.2.3` the GitHub release contains exactly what the Terraform
Registry requires (developer.hashicorp.com/terraform/registry/providers/publishing):

- `terraform-provider-dadispace_1.2.3_<os>_<arch>.zip`, each containing the
  binary `terraform-provider-dadispace_v1.2.3` (`.exe` on Windows), for the
  scaffolding platform matrix, which covers the Registry's recommended set;
- `terraform-provider-dadispace_1.2.3_manifest.json` (`protocol_versions`
  `["6.0"]`, Plugin Framework);
- `terraform-provider-dadispace_1.2.3_SHA256SUMS` listing exactly those zips
  and the manifest;
- `terraform-provider-dadispace_1.2.3_SHA256SUMS.sig`, a binary detached
  signature by the release key above.

## Failure and recovery

If the build or signing fails, no GitHub release is created; fix the cause and
issue a new SemVer tag. If the Registry rejects an ingested release (shown in
the HCP Terraform public namespace), leave that version and publish a new one.
Never replace assets under a version that consumers may have locked.

## Generated documentation

Provider schema pages are build artifacts checked into source for private
registry and code-review visibility:

```shell
make generate
make generated-check
```

The generator and its transitive dependencies are locked in `tools/go.mod` and
`tools/go.sum`. Generation uses that standalone module with read-only resolution;
do not add a command version suffix that bypasses its security updates.
CI uses Terraform 1.15.8 and fails for either modified generated files
or newly generated untracked files. Schema changes and their generated docs
therefore land in the same commit.
