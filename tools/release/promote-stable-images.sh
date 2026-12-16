#!/usr/bin/env bash
# Promote the highest patch of the highest Chatto line at least 14 days old.
# PUBLISH=true permits registry writes. IMAGE_NAMESPACE defaults to Chatto's GHCR namespace.
set -euo pipefail

: "${GH_REPO:?}"
if [[ $# != 0 ]]; then
  echo 'Stable promotion selects the version automatically. Supply no arguments.' >&2
  exit 1
fi

# GitHub lists all products together. Only final Chatto releases start a line.
# Compare numeric major/minor pairs and apply the cutoff once per line, so a
# new patch can ship immediately even while the next line waits.
cutoff=$(( $(date +%s) - 14 * 86400 ))
version=$(
  gh api --paginate "repos/$GH_REPO/releases?per_page=100" |
    jq -sr --argjson cutoff "$cutoff" '
      [ .[][]
        | select(.draft == false and .prerelease == false and .published_at != null)
        | select(.tag_name | test("^v(0|[1-9][0-9]*)[.](0|[1-9][0-9]*)[.](0|[1-9][0-9]*)$"))
        | {version: (.tag_name[1:] | split(".") | map(tonumber)), published: (.published_at | fromdateiso8601)}
      ]
      | group_by(.version[:2])
      | map(select(any(.published <= $cutoff)) | max_by(.version))
      | max_by(.version).version // empty
      | join(".")
    '
)
if [[ -z "$version" ]]; then
  echo 'No Chatto release qualifies for stable promotion yet.'
  exit 0
fi

# shellcheck source=tools/release/promote-images.sh
source "$(dirname "${BASH_SOURCE[0]}")/promote-images.sh" stable "$version"
