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

1. Merge only after unit, race, lint, build, and generated-documentation checks
   pass.
2. Run the protected **Real DadiSpace Acceptance** workflow before tagging so
   failures are found without creating a release candidate.
3. Choose a canonical SemVer tag such as `v1.2.3` or `v1.3.0-rc.1`.
4. Create and push the tag. Never move or reuse a released tag.
5. Approve the protected release job after checking its commit and acceptance
   evidence.

The tag-triggered release workflow first repeats the complete real acceptance
suite against the exact tagged commit using the isolated
`dadispace-acceptance` environment. The release job cannot start until that
gate succeeds. It then:

1. validates that the tag is canonical SemVer and points to the checked-out
   commit;
2. verifies locked modules and runs the race-enabled Go tests with
   `-mod=readonly`;
3. installs exact Syft, GitHub CLI, GoReleaser, Terraform, and OpenTofu
   versions; every GitHub Action is pinned to a full commit SHA;
4. imports the environment-scoped GPG key;
5. asks GoReleaser to build reproducible cross-platform archives, SPDX JSON
   SBOMs, the SHA-256 checksum, and its detached signature without publishing;
6. verifies every archive, signature, manifest, and expected SBOM;
7. creates network and filesystem mirror layouts from those exact archives;
8. installs and launches the provider from the packed mirror with both
   Terraform and OpenTofu;
9. checks that release preparation changed no tracked source; and
10. creates the release in the private GitHub repository.

GoReleaser does not run `go mod tidy` or any other source-mutating hook. Release
builds use the committed `go.mod` and `go.sum` in read-only mode.

## Artifact contract

For version `1.2.3`, the private release contains:

- `terraform-provider-dadispace_1.2.3_<os>_<arch>.zip`
- a matching `.zip.spdx.json` SPDX SBOM for each archive
- `terraform-provider-dadispace_1.2.3_SHA256SUMS`
- `terraform-provider-dadispace_1.2.3_SHA256SUMS.sig`
- `terraform-provider-dadispace_1.2.3_manifest.json`
- `terraform-provider-dadispace_1.2.3_release-public-key.asc`

The supported release matrix is Darwin, FreeBSD, Linux, and Windows on AMD64
and ARM64. Changing that matrix requires updating the expected artifact count
and smoke-test policy in the same review.

## Failure and recovery

If any build, signature, checksum, SBOM, mirror, or installation check fails,
the workflow stops before creating the GitHub release. Fix the cause and issue
a new SemVer tag. Never replace assets under a version that consumers may have
locked.

If publication fails after all verification, confirm that no release was
created before rerunning. If a partial private GitHub release exists, preserve
its evidence, delete it only through the approved release incident procedure,
and publish a new version rather than silently replacing consumed assets.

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
