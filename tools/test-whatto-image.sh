#!/usr/bin/env bash
# Starts the Whatto Chatto image and checks that the web server sends each
# kind of page with the correct status and headers.
#
# Usage: tools/test-whatto-image.sh <image>

set -euo pipefail

image="${1:?Give the image to test.}"
port="${WHATTO_TEST_PORT:-18080}"
base="http://127.0.0.1:${port}"

container="$(docker run --detach --rm --publish "127.0.0.1:${port}:8080" "$image")"
trap 'docker stop "$container" >/dev/null' EXIT

for _ in $(seq 1 30); do
  if curl --silent --fail "${base}/healthz" >/dev/null; then break; fi
  sleep 1
done

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

# Prints the status code of a GET request.
status() {
  curl --silent --output /dev/null --write-out '%{http_code}' "${base}$1"
}

# Prints the value of one response header of a GET request.
header() {
  curl --silent --output /dev/null --dump-header - "${base}$1" |
    tr -d '\r' | awk -F': ' -v name="$2" 'tolower($1) == tolower(name) { print $2 }'
}

for path in / /records /records/ADR-001 /glossary /deep-dives /deep-dives/the-log-of-facts \
  /design-system /design-system/frame/actions /search.json /favicon.svg /og.png; do
  [ "$(status "$path")" = 200 ] || fail "${path} did not return 200"
done

[ "$(status /no-such-page)" = 404 ] || fail "an unknown address did not return 404"
curl --silent "${base}/no-such-page" | grep -q '<html' || fail "the 404 response has no page"

[ "$(header / Cache-Control)" = "no-cache" ] || fail "a page can be cached"
[ "$(header / X-Frame-Options)" = "SAMEORIGIN" ] || fail "a page has no X-Frame-Options header"
[ "$(header / X-Content-Type-Options)" = "nosniff" ] || fail "a page has no X-Content-Type-Options header"
[ -n "$(header / Strict-Transport-Security)" ] || fail "a page has no Strict-Transport-Security header"

curl --silent "${base}/deep-dives/the-log-of-facts" |
  grep -q 'property="og:image" content="https://whatto.chatto.run/og.png"' ||
  fail "a page has no link preview image"

asset="$(curl --silent "${base}/" | grep -o '/_app/immutable/[^"]*' | head -n 1)"
[ -n "$asset" ] || fail "the overview page names no built asset"
[ "$(status "$asset")" = 200 ] || fail "${asset} did not return 200"
case "$(header "$asset" Cache-Control)" in
  *immutable*) ;;
  *) fail "a built asset is not cached as immutable" ;;
esac

echo "The image serves the site correctly."
