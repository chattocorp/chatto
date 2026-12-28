#!/usr/bin/env bash
# mise reads the root Sweet manifest before it installs tools. Use only Bash builtins.
set -euo pipefail

version=
prerelease=false
while IFS= read -r line || [[ -n "$line" ]]; do
  case "$line" in
    version:*) version=${line#version:} ;;
    prerelease:*) prerelease=true ;;
  esac
done < .sweet.yml

# Match the plain SemVer value that Sweet writes. Only the prerelease suffix
# affects the decision. Build metadata never carries over to the dev version.
number='(0|[1-9][0-9]*)'
identifier='(0|[1-9][0-9]*|[0-9A-Za-z-]*[A-Za-z-][0-9A-Za-z-]*)'
build='[0-9A-Za-z-]+'
semver="$number\.$number\.$number(-$identifier(\.$identifier)*)?(\+$build(\.$build)*)?"
if [[ ! "$version" =~ ^[[:space:]]+${semver}[[:space:]]*$ ]]; then
  echo 'Missing or invalid version in .sweet.yml' >&2
  exit 1
fi

major=${BASH_REMATCH[1]}
minor=${BASH_REMATCH[2]}
patch=${BASH_REMATCH[3]}
if [[ -n "${BASH_REMATCH[4]}" ]]; then
  echo "$major.$minor.$patch-dev"
elif [[ "$prerelease" == true ]]; then
  echo "$major.$((minor + 1)).0-dev"
else
  echo "$major.$minor.$((patch + 1))-dev"
fi
