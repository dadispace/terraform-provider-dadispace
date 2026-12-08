#!/usr/bin/env bash
set -euo pipefail

cli="${1:-}"
version="${2:-}"
mirror_root="${3:-}"
source_address="dadispace/dadispace"

if [[ "${cli}" != "terraform" && "${cli}" != "tofu" ]]; then
  printf 'first argument must be terraform or tofu\n' >&2
  exit 1
fi
command -v "${cli}" >/dev/null || {
  printf '%s is not installed\n' "${cli}" >&2
  exit 1
}
command -v jq >/dev/null || {
  printf 'jq is required\n' >&2
  exit 1
}

mirror_root="$(cd "${mirror_root}" && pwd)"
work_dir="$(mktemp -d)"
trap 'rm -rf "${work_dir}"' EXIT

cat >"${work_dir}/cli.tfrc" <<EOF
provider_installation {
  filesystem_mirror {
    path    = "${mirror_root}"
    include = ["${source_address}"]
  }
}
EOF

cat >"${work_dir}/main.tf" <<EOF
terraform {
  required_providers {
    dadispace = {
      source  = "${source_address}"
      version = "= ${version}"
    }
  }
}
EOF

(
  cd "${work_dir}"
  export TF_CLI_CONFIG_FILE="${work_dir}/cli.tfrc"
  "${cli}" init -backend=false -input=false -no-color
  "${cli}" providers schema -json |
    jq -e --arg source "${source_address}" \
      '.provider_schemas[$source].provider.block != null' >/dev/null
)

printf '%s installed and launched DadiSpace provider %s from the produced mirror archive\n' \
  "${cli}" "${version}"
