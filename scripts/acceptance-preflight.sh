#!/usr/bin/env bash
set -euo pipefail

: "${DADISPACE_ENDPOINT:?DADISPACE_ENDPOINT must be supplied by the protected acceptance environment}"
: "${DADISPACE_TOKEN:?DADISPACE_TOKEN must be supplied by the protected acceptance environment}"
: "${DADISPACE_ACC_REGION:?DADISPACE_ACC_REGION must identify the acceptance region}"
: "${DADISPACE_ACC_KUBERNETES_VERSION:?DADISPACE_ACC_KUBERNETES_VERSION must identify an admitted Kubernetes version}"
: "${DADISPACE_ACC_KUBERNETES_MACHINE_TYPE:?DADISPACE_ACC_KUBERNETES_MACHINE_TYPE must identify an admitted worker size}"

if [[ "${DADISPACE_ACC_REGIONAL:-}" != "1" ]]; then
  printf 'DADISPACE_ACC_REGIONAL=1 is required; refusing to report a catalog-only run as regional acceptance\n' >&2
  exit 1
fi

if [[ ! "${DADISPACE_ACC_REGION}" =~ ^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$ ]]; then
  printf 'DADISPACE_ACC_REGION must be a lowercase DNS label\n' >&2
  exit 1
fi

endpoint="${DADISPACE_ENDPOINT%/}"
response_file="$(mktemp)"
trap 'rm -f "${response_file}"' EXIT

api_get() {
  local path="$1"
  local status
  status="$(
    curl \
      --silent \
      --show-error \
      --location \
      --connect-timeout 10 \
      --max-time 45 \
      --output "${response_file}" \
      --write-out '%{http_code}' \
      --header "Authorization: Bearer ${DADISPACE_TOKEN}" \
      --header 'Accept: application/json' \
      "${endpoint}/api/v1${path}"
  )"
  if [[ ! "${status}" =~ ^2 ]]; then
    printf 'DadiSpace preflight GET %s failed with HTTP %s\n' "${path}" "${status}" >&2
    jq -c '{code, message, error}' "${response_file}" >&2 2>/dev/null || true
    exit 1
  fi
  jq -e . "${response_file}" >/dev/null
}

api_get "/regions"
if ! jq -e --arg region "${DADISPACE_ACC_REGION}" '
  (.data // .) |
  (if type == "array" then .
   elif type == "object" and (.regions | type) == "array" then .regions
   elif type == "object" and (.items | type) == "array" then .items
   else [] end) |
  any(.[];
    .code == $region and
    ((.status // "available") | ascii_downcase) != "unavailable" and
    ((.status // "available") | ascii_downcase) != "disabled"
  )
' "${response_file}" >/dev/null; then
  printf 'acceptance region %s is absent or unavailable\n' "${DADISPACE_ACC_REGION}" >&2
  exit 1
fi

catalog_has_entries() {
  local path="$1"
  local label="$2"
  api_get "${path}"
  if ! jq -e '
    (.data // .) |
    (if type == "array" then .
     elif (.classes | type) == "array" then .classes
     elif (.items | type) == "array" then .items
     elif (.images | type) == "array" then .images
     else [] end) |
    length > 0
  ' "${response_file}" >/dev/null; then
    printf '%s catalog is empty in acceptance region %s\n' \
      "${label}" "${DADISPACE_ACC_REGION}" >&2
    exit 1
  fi
}

catalog_has_entries \
  "/regions/${DADISPACE_ACC_REGION}/compute/machine-types" \
  "machine type"
catalog_has_entries \
  "/regions/${DADISPACE_ACC_REGION}/compute/images" \
  "image"

printf 'real DadiSpace endpoint, authentication, region, machine types, and images are ready\n'
