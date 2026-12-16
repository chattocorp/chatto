#!/usr/bin/env bash
# Promote the highest patch of the highest Chatto line at least 14 days old.
# PUBLISH=true permits registry writes. IMAGE_NAMESPACE defaults to Chatto's GHCR namespace.
set -euo pipefail

: "${GH_REPO:?}"
image_namespace=${IMAGE_NAMESPACE:-ghcr.io/chattocorp}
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

# Require one final version across all platforms of a source image or alias.
image_version() {
  docker buildx imagetools inspect --format '{{json .Image}}' "$1" | jq -er '
    (if has("config") then [.] else [.[]] end)
    | map(.config.Labels["org.opencontainers.image.version"])
    | unique
    | if length == 1 and (.[0] | type == "string" and test("^(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)$"))
      then .[0] else error("The image must have one stable version across all platforms.") end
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

  # A final version tag must never promote a prerelease or a different build version.
  source_version=$(image_version "$image@$source_digest")
  if [[ "$source_version" != "$version" ]]; then
    echo "$image:$version contains version $source_version." >&2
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
      alias_version=$(image_version "$image@$target_digest")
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

# Recheck the selected tag after registry inspection, before the first write.
if [[ "${PUBLISH:-false}" == true && ${#targets[@]} -gt 0 ]]; then
  release=$(gh api "repos/$GH_REPO/releases/tags/v$version")
  if ! jq -e --arg tag "v$version" '
    .tag_name == $tag and .draft == false and .prerelease == false and .published_at != null
  ' <<< "$release" >/dev/null; then
    echo "v$version must still be a published final Chatto release." >&2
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
