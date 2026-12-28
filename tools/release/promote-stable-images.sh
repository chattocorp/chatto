#!/usr/bin/env bash
# Promote one explicitly selected final Chatto release.
# PUBLISH=true permits registry writes. IMAGE_NAMESPACE defaults to Chatto's GHCR namespace.
set -euo pipefail

: "${GH_REPO:?}"
number='(0|[1-9][0-9]*)'
if [[ $# != 1 || ! $1 =~ ^${number}[.]${number}[.]$number$ ]]; then
  echo 'Supply one final Chatto version in X.Y.Z format, for example 0.6.2.' >&2
  exit 1
fi

# shellcheck source=tools/release/promote-images.sh
source "$(dirname "${BASH_SOURCE[0]}")/promote-images.sh" stable "$1"
