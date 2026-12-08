#!/usr/bin/env bash
set -euo pipefail

tag="${1:-}"
semver='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$'

if [[ ! "${tag}" =~ ${semver} ]]; then
  printf 'release tag must be canonical SemVer with a v prefix; got %q\n' "${tag}" >&2
  exit 1
fi

tag_commit="$(git rev-list -n 1 "${tag}")"
head_commit="$(git rev-parse HEAD)"
if [[ "${tag_commit}" != "${head_commit}" ]]; then
  printf 'release tag %s points to %s, but the checked-out commit is %s\n' \
    "${tag}" "${tag_commit}" "${head_commit}" >&2
  exit 1
fi

printf 'validated release tag %s at %s\n' "${tag}" "${head_commit}"
