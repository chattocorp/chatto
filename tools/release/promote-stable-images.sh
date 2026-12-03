#!/usr/bin/env bash
# Promote one published stable Chatto version (X.Y.Z).
# PUBLISH=true permits registry writes. IMAGE_NAMESPACE defaults to Chatto's GHCR namespace.
set -euo pipefail

: "${GH_REPO:?}"
image_namespace=${IMAGE_NAMESPACE:-ghcr.io/chattocorp}
version=${1:-}

if [[ $# != 1 || ! "$version" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
  echo 'Enter one exact stable Chatto version (X.Y.Z).' >&2
  exit 1
fi

tag="v$version"
release=$(gh api "repos/${GH_REPO}/releases/tags/$tag")
if ! jq -e --arg tag "$tag" '
  .tag_name == $tag and .draft == false and .prerelease == false and .published_at != null
' <<< "$release" >/dev/null; then
  echo "$tag must be a published stable Chatto release." >&2
  exit 1
fi

image_digest() {
  docker buildx imagetools inspect --format '{{.Manifest.Digest}}' "$1"
}

existing_digest() {
  local result
  if result=$(image_digest "$1" 2>&1); then
    printf '%s\n' "$result"
  elif [[ "$result" != *": $1: not found" && "$result" != *"manifest unknown"* ]]; then
    echo "$result" >&2
    return 1
  fi
}

# Compare against the version recorded in every platform of the current alias.
stable_alias_version() {
  docker buildx imagetools inspect --format '{{json .Image}}' "$1" | jq -er '
    (if has("config") then [.] else [.[]] end)
    | map(.config.Labels["org.opencontainers.image.version"])
    | unique
    | if length == 1 and (.[0] | type == "string" and test("^(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)$"))
      then .[0] else error("The stable image must have one stable version across all platforms.") end
  '
}

echo "Selected Chatto $version."

# Check both repositories before publishing. The server tag is the signal for Flux.
targets=()
target_digests=()
for image in "$image_namespace/chatto-client" "$image_namespace/chatto"; do
  source_digest=$(image_digest "$image:$version")
  if [[ ! "$source_digest" =~ ^sha256:[0-9a-f]{64}$ ]]; then
    echo "Invalid digest for $image:$version: $source_digest" >&2
    exit 1
  fi

  for tag in "stable-$version" stable; do
    target="$image:$tag"
    target_digest=$(existing_digest "$target")
    if [[ "$target_digest" == "$source_digest" ]]; then
      echo "$target already points to $source_digest."
      continue
    fi

    if [[ -n "$target_digest" ]]; then
      if [[ "$tag" != stable ]]; then
        echo "$target already exists with a different digest." >&2
        exit 1
      fi
      alias_version=$(stable_alias_version "$image@$target_digest")
      order=$(jq -nr --arg current "$alias_version" --arg next "$version" '
        def numbers: split(".") | map(tonumber);
        if $current == $next then "same"
        elif ($current | numbers) > ($next | numbers) then "newer"
        else "older" end
      ')
      case "$order" in
        newer)
          echo "$target already points to a newer version ($alias_version)." >&2
          exit 1
          ;;
        same)
          echo "$target already points to $version with a different digest." >&2
          exit 1
          ;;
      esac
    fi

    targets+=("$target")
    target_digests+=("$source_digest")
  done
done

for index in "${!targets[@]}"; do
  target=${targets[index]}
  digest=${target_digests[index]}
  if [[ "${PUBLISH:-false}" == true ]]; then
    docker buildx imagetools create --prefer-index=false --tag "$target" "${target%:*}@$digest"
    if [[ "$(image_digest "$target")" != "$digest" ]]; then
      echo "$target does not point to $digest after publication." >&2
      exit 1
    fi
    echo "Published $target at $digest."
  else
    echo "Would publish $target at $digest."
  fi
done
