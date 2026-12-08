#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 DadiSpace
# SPDX-License-Identifier: MPL-2.0
#
# Validates a built provider release directory against the Terraform Registry
# "Manually Preparing a Release" criteria before (or after) publication:
#   - zips named terraform-provider-dadispace_{VERSION}_{OS}_{ARCH}.zip, each
#     containing the binary terraform-provider-dadispace_v{VERSION}[.exe];
#   - the recommended OS/arch set is present;
#   - {VERSION}_manifest.json declares protocol_versions ["6.0"] (Plugin Framework);
#   - SHA256SUMS lists exactly the zips and the manifest, with matching digests;
#   - SHA256SUMS.sig is a binary (not armored) detached signature verifying with
#     release-keys/dadispace-provider-release.asc;
#   - docs/index.md, docs/resources/*.md and docs/data-sources/*.md exist.
# With --repo OWNER/NAME --tag vX.Y.Z it also checks the GitHub release is not a
# draft and that no branch shares the tag's name.
set -euo pipefail

usage() { printf 'usage: %s DIST_DIR [--repo OWNER/NAME --tag vX.Y.Z]\n' "$0" >&2; exit 2; }
dist="${1:-}"; [[ -n "$dist" && -d "$dist" ]] || usage; shift
repo=""; tag=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --repo) repo="${2:?}"; shift 2 ;;
    --tag) tag="${2:?}"; shift 2 ;;
    *) usage ;;
  esac
done

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
name="terraform-provider-dadispace"
key="${PROVIDER_RELEASE_PUBLIC_KEY:-$root/release-keys/dadispace-provider-release.asc}"
fail() { printf 'registry release check failed: %s\n' "$*" >&2; exit 1; }

sums="$(find "$dist" -maxdepth 1 -type f -name "${name}_*_SHA256SUMS" | head -n 2)"
[[ -n "$sums" && "$(wc -l <<<"$sums" | tr -d ' ')" == 1 ]] || fail "expected exactly one SHA256SUMS in $dist"
version="$(basename "$sums")"; version="${version#"${name}_"}"; version="${version%_SHA256SUMS}"
[[ -z "$tag" || "v$version" == "$tag" ]] || fail "SHA256SUMS version $version does not match tag $tag"

# Recommended set (developer.hashicorp.com/terraform/registry/providers/os-arch).
recommended="darwin_amd64 darwin_arm64 freebsd_386 freebsd_amd64 freebsd_arm linux_386 linux_amd64 linux_arm linux_arm64 windows_386 windows_amd64"
zips=()
while IFS= read -r zip; do zips+=("$(basename "$zip")"); done < <(find "$dist" -maxdepth 1 -type f -name "${name}_${version}_*.zip" | LC_ALL=C sort)
[[ ${#zips[@]} -gt 0 ]] || fail "no provider zips for $version"
for target in $recommended; do
  [[ -f "$dist/${name}_${version}_${target}.zip" ]] || fail "missing recommended platform $target"
done

for zip in "${zips[@]}"; do
  target="${zip#"${name}_${version}_"}"; target="${target%.zip}"
  [[ "$target" =~ ^(darwin|freebsd|linux|windows)_(386|amd64|arm|arm64|s390x)$ ]] || fail "unexpected zip name $zip"
  binary="${name}_v${version}"; [[ "$target" == windows_* ]] && binary="$binary.exe"
  unzip -Z1 "$dist/$zip" | grep -qx "$binary" || fail "$zip does not contain $binary"
done

manifest="$dist/${name}_${version}_manifest.json"
[[ -f "$manifest" ]] || manifest="$root/terraform-registry-manifest.json"
python3 - "$manifest" <<'PY' || fail "manifest must be version 1 with protocol_versions [\"6.0\"]"
import json, sys
doc = json.load(open(sys.argv[1]))
assert doc.get("version") == 1 and doc["metadata"]["protocol_versions"] == ["6.0"]
PY

expected="$(printf '%s\n' "${zips[@]}" "${name}_${version}_manifest.json" | LC_ALL=C sort)"
listed="$(awk '{ print $2 }' "$sums" | LC_ALL=C sort)"
[[ "$listed" == "$expected" ]] || fail "SHA256SUMS must list exactly the zips and manifest; got: $(tr '\n' ' ' <<<"$listed")"
while read -r digest file; do
  path="$dist/$file"; [[ "$file" == *_manifest.json && ! -f "$path" ]] && path="$root/terraform-registry-manifest.json"
  [[ "$(shasum -a 256 "$path" | cut -d' ' -f1)" == "$digest" ]] || fail "digest mismatch for $file"
done < "$sums"

sig="$sums.sig"
[[ -s "$sig" ]] || fail "missing $(basename "$sig")"
head -c 5 "$sig" | grep -q -- '-----' && fail "SHA256SUMS.sig must be a binary signature, not ASCII-armored"
home="$(mktemp -d /tmp/registry-verify.XXXXXX)"; trap 'rm -rf "$home"' EXIT; chmod 700 "$home"
GNUPGHOME="$home" gpg --batch --quiet --import "$key" >/dev/null 2>&1 || fail "cannot import $key"
GNUPGHOME="$home" gpg --batch --verify "$sig" "$sums" >/dev/null 2>&1 || fail "SHA256SUMS.sig does not verify with the release key"

for path in docs/index.md docs/resources docs/data-sources; do
  [[ -e "$root/$path" ]] || fail "registry docs layout requires $path"
done
ls "$root"/docs/resources/*.md >/dev/null 2>&1 || fail "docs/resources has no pages"
ls "$root"/docs/data-sources/*.md >/dev/null 2>&1 || fail "docs/data-sources has no pages"

if [[ -n "$repo" ]]; then
  [[ -n "$tag" ]] || usage
  if gh api "repos/$repo/branches/$tag" >/dev/null 2>&1; then fail "a branch is named like tag $tag"; fi
  draft="$(gh api "repos/$repo/releases/tags/$tag" --jq .draft 2>/dev/null || echo missing)"
  [[ "$draft" == false ]] || fail "GitHub release $tag is missing or a draft ($draft)"
fi
printf 'registry release criteria OK: %s (%d zips)\n' "$version" "${#zips[@]}"
