#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 DadiSpace
# SPDX-License-Identifier: MPL-2.0
#
# Run `terraform validate` against every example directory with the provider
# built from this checkout (dev_overrides; no network, no credentials).
# Usage: scripts/validate-examples.sh [EXTRA_EXAMPLE_DIR ...]
set -euo pipefail

provider_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
terraform_bin="${TERRAFORM:-terraform}"
command -v "${terraform_bin}" >/dev/null || { printf 'terraform is required\n' >&2; exit 1; }

work="$(mktemp -d)"
trap 'rm -rf "${work}"' EXIT
mkdir -p "${work}/bin"
(cd "${provider_root}" && go build -trimpath -o "${work}/bin/terraform-provider-dadispace" .)
cat > "${work}/terraformrc" <<EOF
provider_installation {
  dev_overrides {
    "dadispace/dadispace"                       = "${work}/bin"
    "registry.terraform.io/dadispace/dadispace" = "${work}/bin"
  }
  direct {}
}
EOF

example_dirs=()
for dir in "${provider_root}"/examples/provider "${provider_root}"/examples/complete \
  "${provider_root}"/examples/resources/* "${provider_root}"/examples/data-sources/* \
  "${provider_root}"/examples/ephemeral-resources/* "$@"; do
  [[ -d "${dir}" ]] && example_dirs+=("${dir}")
done
[[ ${#example_dirs[@]} -gt 0 ]] || { printf 'no example directories found\n' >&2; exit 1; }

failures=0
for dir in "${example_dirs[@]}"; do
  case_dir="${work}/case-$(printf '%s' "${dir}" | shasum | cut -c1-12)"
  mkdir -p "${case_dir}"
  cp "${dir}"/*.tf "${case_dir}/"
  if ! grep -qs 'required_providers' "${case_dir}"/*.tf; then
    cp "${provider_root}/examples/provider/provider.tf" "${case_dir}/zz_provider.tf"
  fi
  # Declare inputs the documentation snippet references but does not declare.
  for name in $(grep -ho 'var\.[a-z_][a-z0-9_]*' "${case_dir}"/*.tf | sed 's/^var\.//' | sort -u); do
    if ! grep -qs "variable \"${name}\"" "${case_dir}"/*.tf; then
      printf 'variable "%s" {\n  type = any\n}\n' "${name}" >> "${case_dir}/zz_inputs.tf"
    fi
  done
  if output="$(cd "${case_dir}" && TF_CLI_CONFIG_FILE="${work}/terraformrc" TF_IN_AUTOMATION=1 \
      "${terraform_bin}" validate -no-color 2>&1)"; then
    printf 'ok    %s\n' "${dir#"${provider_root}"/}"
  else
    printf 'FAIL  %s\n%s\n' "${dir}" "$(printf '%s\n' "${output}" | sed -n '/^Error\|^Warning/,$p' | head -40)"
    failures=$((failures + 1))
  fi
done
if [[ ${failures} -gt 0 ]]; then
  printf '%d example director%s failed terraform validate\n' "${failures}" "$([[ ${failures} -eq 1 ]] && echo y || echo ies)" >&2
  exit 1
fi
printf 'all %d example directories passed terraform validate\n' "${#example_dirs[@]}"
