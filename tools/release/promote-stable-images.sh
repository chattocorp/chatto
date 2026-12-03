#!/usr/bin/env bash
# Promote the highest Chatto version published for at least 7 days.
# PUBLISH=true permits registry writes. IMAGE_NAMESPACE defaults to Chatto's GHCR namespace.
set -euo pipefail

: "${GH_REPO:?}"
image_namespace=${IMAGE_NAMESPACE:-ghcr.io/chattocorp}
minimum_age_days=7
cutoff=$(( $(date +%s) - minimum_age_days * 86400 ))
# The stable stream already runs this version when image promotion starts.
minimum_version=0.6.0

version=$(gh api --paginate --slurp "repos/${GH_REPO}/releases?per_page=100" |
  jq -r --argjson cutoff "$cutoff" --arg minimum_version "$minimum_version" '
    def version_numbers: split(".") | map(tonumber);
    [ .[][]
      | select(.draft == false and .prerelease == false and .published_at != null)
      | select(.tag_name | test("^v(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)$"))
      | select((.published_at | fromdateiso8601) <= $cutoff)
      | .tag_name | ltrimstr("v")
      | select(version_numbers >= ($minimum_version | version_numbers))
    ] | max_by(version_numbers) // empty
  ')

if [[ -z "$version" ]]; then
  echo "No stable Chatto release at or above $minimum_version has been published for $minimum_age_days days."
  exit 0
fi

image_digest() {
  docker buildx imagetools inspect --format '{{.Manifest.Digest}}' "$1"
}

echo "Selected Chatto $version."

# Check both source images before publishing. The server tag is the signal for Flux.
images=("$image_namespace/chatto-client" "$image_namespace/chatto")
digests=()
publish_images=()
for image in "${images[@]}"; do
  source_digest=$(image_digest "$image:$version")
  if [[ ! "$source_digest" =~ ^sha256:[0-9a-f]{64}$ ]]; then
    echo "Invalid digest for $image:$version: $source_digest" >&2
    exit 1
  fi
  digests+=("$source_digest")

  target="$image:stable-$version"
  if target_digest=$(image_digest "$target" 2>&1); then
    if [[ "$target_digest" != "$source_digest" ]]; then
      echo "$target already exists with a different digest." >&2
      exit 1
    fi
    echo "$target already points to $source_digest."
    publish_images+=(false)
  elif [[ "$target_digest" == *": $target: not found" || "$target_digest" == *"manifest unknown"* ]]; then
    publish_images+=(true)
  else
    echo "$target_digest" >&2
    exit 1
  fi
done

for index in "${!images[@]}"; do
  if [[ "${publish_images[index]}" == false ]]; then
    continue
  fi
  image=${images[index]}
  digest=${digests[index]}
  target="$image:stable-$version"
  if [[ "${PUBLISH:-false}" == true ]]; then
    docker buildx imagetools create --prefer-index=false --tag "$target" "$image@$digest"
    if [[ "$(image_digest "$target")" != "$digest" ]]; then
      echo "$target does not point to $digest after publication." >&2
      exit 1
    fi
    echo "Published $target at $digest."
  else
    echo "Would publish $target at $digest."
  fi
done
