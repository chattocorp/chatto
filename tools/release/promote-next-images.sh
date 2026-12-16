#!/usr/bin/env bash
# Recompute next after publication, inside the workflow's shared concurrency
# group. A retry or maintenance release may be older than the current maximum.
set -euo pipefail

: "${GH_REPO:?}"
script_dir=$(dirname "${BASH_SOURCE[0]}")
version=$(
  gh api --paginate "repos/$GH_REPO/releases?per_page=100" |
    jq -sr -L "$script_dir" '
      include "image-version";
      [ .[][]
        | select(.draft == false and .published_at != null)
        | select(.tag_name | startswith("v"))
        | select(.prerelease == (.tag_name | contains("-")))
        | .tag_name[1:]
        | select(valid_version("next"))
      ] | max_by(precedence) // empty
    '
)
if [[ -z "$version" ]]; then
  echo 'No published Chatto release found for next.' >&2
  exit 1
fi

# shellcheck source=tools/release/promote-images.sh
source "$script_dir/promote-images.sh" next "$version"
