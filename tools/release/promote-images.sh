#!/usr/bin/env bash
# Shared by the two promotion scripts after they select a published release.
# Validate both repositories before the first write. Only stable emits a
# versioned promotion tag for Flux. Never derive the channel from event data.
set -euo pipefail

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  echo 'Run promote-next-images.sh or promote-stable-images.sh to select a release.' >&2
  exit 1
fi

channel=${1:?}
version=${2:?}
image_namespace=${IMAGE_NAMESPACE:-ghcr.io/chattocorp}
script_dir=$(dirname "${BASH_SOURCE[0]}")
case "$channel" in
  stable) tags=("stable-$version" stable) ;;
  next) tags=(next) ;;
  *) exit 1 ;;
esac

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

# All platforms must agree. Only next accepts a prerelease label.
image_version() {
  docker buildx imagetools inspect --format '{{json .Image}}' "$1" | jq -er -L "$script_dir" --arg channel "$channel" '
    include "image-version";
    (if has("config") then [.] else [.[]] end)
    | map(.config.Labels["org.opencontainers.image.version"])
    | unique
    | if length == 1 and (.[0] | valid_version($channel))
      then .[0] else error("The image must have one \($channel) version across all platforms.") end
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

  # Require the selected version even if the registry tag has been moved.
  source_version=$(image_version "$image@$source_digest")
  if [[ "$source_version" != "$version" ]]; then
    echo "$image:$version contains version $source_version." >&2
    exit 1
  fi

  for tag in "${tags[@]}"; do
    target="$image:$tag"
    target_digest=$(existing_digest "$target")
    if [[ "$target_digest" == "$source_digest" ]]; then
      echo "$target already points to $source_digest."
      continue
    fi

    if [[ -n "$target_digest" ]]; then
      if [[ "$tag" != "$channel" ]]; then
        echo "$target already exists with a different digest." >&2
        exit 1
      fi
      alias_version=$(image_version "$image@$target_digest")
      order=$(jq -nr -L "$script_dir" --arg current "$alias_version" --arg next "$version" '
        include "image-version";
        if $current == $next then "same"
        elif ($current | precedence) > ($next | precedence) then "newer"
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

# Recheck the selected tag after registry inspection, before the first write.
if [[ "${PUBLISH:-false}" == true && ${#targets[@]} -gt 0 ]]; then
  release=$(gh api "repos/$GH_REPO/releases/tags/v$version")
  if ! jq -e --arg tag "v$version" '
    .tag_name == $tag and .draft == false and .published_at != null and
    .prerelease == ($tag | contains("-"))
  ' <<< "$release" >/dev/null; then
    echo "v$version must still be a published Chatto release with matching prerelease status." >&2
    exit 1
  fi
fi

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
