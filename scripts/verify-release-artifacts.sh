#!/usr/bin/env bash
set -euo pipefail

dist_dir="${1:-dist}"
project_name="terraform-provider-dadispace"
expected_targets="${EXPECTED_PROVIDER_TARGETS:-8}"
expected_fingerprint="${DADISPACE_RELEASE_FINGERPRINT:-27A4EB08B61377314CF66E8EFC92D1EB99B5981A}"

for command in gpg gpgv find awk; do
  command -v "${command}" >/dev/null || {
    printf '%s is required to verify release artifacts\n' "${command}" >&2
    exit 1
  }
done

checksum_file="$(
  find "${dist_dir}" -maxdepth 1 -type f \
    -name "${project_name}_*_SHA256SUMS" -print -quit
)"
if [[ -z "${checksum_file}" ]]; then
  printf 'release checksum file is missing\n' >&2
  exit 1
fi
signature_file="${checksum_file}.sig"
if [[ ! -f "${signature_file}" ]]; then
  printf 'detached checksum signature is missing: %s\n' "${signature_file}" >&2
  exit 1
fi
public_key_file="$(
  find "${dist_dir}" -maxdepth 1 -type f \
    -name "${project_name}_*_release-public-key.asc" -print -quit
)"
if [[ -z "${public_key_file}" ]]; then
  printf 'versioned release public key is missing\n' >&2
  exit 1
fi

verification_home="$(mktemp -d)"
trap 'rm -rf "${verification_home}"' EXIT
chmod 700 "${verification_home}"
actual_fingerprint="$(
  gpg --batch --homedir "${verification_home}" --with-colons \
    --import-options show-only --import \
    "${public_key_file}" 2>/dev/null |
    awk -F: '$1 == "fpr" { print $10; exit }'
)"
if [[ "${actual_fingerprint}" != "${expected_fingerprint}" ]]; then
  printf 'release public key fingerprint mismatch: expected %s, found %s\n' \
    "${expected_fingerprint}" "${actual_fingerprint:-none}" >&2
  exit 1
fi

gpg --batch --yes --dearmor \
  --output "${verification_home}/release-key.gpg" "${public_key_file}"
gpgv --keyring "${verification_home}/release-key.gpg" \
  "${signature_file}" "${checksum_file}"

(
  cd "${dist_dir}"
  checksum_name="$(basename "${checksum_file}")"
  if command -v sha256sum >/dev/null; then
    sha256sum --check "${checksum_name}"
  else
    shasum -a 256 --check "${checksum_name}"
  fi
)

archive_count="$(
  find "${dist_dir}" -maxdepth 1 -type f \
    -name "${project_name}_*_*.zip" | wc -l | tr -d ' '
)"
sbom_count="$(
  find "${dist_dir}" -maxdepth 1 -type f \
    -name "${project_name}_*_*.zip.spdx.json" | wc -l | tr -d ' '
)"
manifest_count="$(
  find "${dist_dir}" -maxdepth 1 -type f \
    -name "${project_name}_*_manifest.json" | wc -l | tr -d ' '
)"
public_key_count="$(
  find "${dist_dir}" -maxdepth 1 -type f \
    -name "${project_name}_*_release-public-key.asc" | wc -l | tr -d ' '
)"

if [[ "${archive_count}" != "${expected_targets}" ]]; then
  printf 'expected %s provider archives, found %s\n' \
    "${expected_targets}" "${archive_count}" >&2
  exit 1
fi
if [[ "${sbom_count}" != "${archive_count}" ]]; then
  printf 'expected one SPDX SBOM per archive; found %s SBOMs for %s archives\n' \
    "${sbom_count}" "${archive_count}" >&2
  exit 1
fi
if [[ "${manifest_count}" != "1" ]]; then
  printf 'expected one Terraform registry manifest, found %s\n' \
    "${manifest_count}" >&2
  exit 1
fi
if [[ "${public_key_count}" != "1" ]]; then
  printf 'expected one release public key, found %s\n' "${public_key_count}" >&2
  exit 1
fi

checksum_covers() {
  local artifact="$1"
  local name
  name="$(basename "${artifact}")"
  if ! awk -v name="${name}" '$2 == name || $2 == "*" name { found = 1 } END { exit !found }' \
    "${checksum_file}"; then
    printf 'signed checksum does not cover %s\n' "${name}" >&2
    exit 1
  fi
}

while IFS= read -r artifact; do
  checksum_covers "${artifact}"
done < <(
  find "${dist_dir}" -maxdepth 1 -type f \( \
    -name "${project_name}_*_*.zip" -o \
    -name "${project_name}_*.zip.spdx.json" -o \
    -name "${project_name}_*_manifest.json" -o \
    -name "${project_name}_*_release-public-key.asc" \
  \) -print
)

printf 'verified %s signed, checksummed provider archives and matching SPDX SBOMs\n' \
  "${archive_count}"
