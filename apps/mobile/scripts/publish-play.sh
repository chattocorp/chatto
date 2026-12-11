#!/usr/bin/env bash
# Release Chatto Mobile for Android to the Google Play internal testing track.
# Run only on an ephemeral CI runner, after mobile-android-sync:
#
#   publish-play.sh bundle   Sign an Android App Bundle with the upload key.
#   publish-play.sh upload   Release that bundle with a service account key.
#
# Each mode gets only its own credentials, so Gradle and its plugins never see
# the service account key.
set -euo pipefail
umask 077

package='eu.chattocorp.chatto.mobile'
bundle='apps/mobile/android/app/build/outputs/bundle/release/app-release.aab'
api="https://androidpublisher.googleapis.com/androidpublisher/v3/applications/$package"
upload_api="https://androidpublisher.googleapis.com/upload/androidpublisher/v3/applications/$package"

require() {
  for variable in "$@"; do
    if [[ -z "${!variable:-}" ]]; then
      echo "::error::Required setting ${variable} is missing."
      exit 1
    fi
  done
}

work="$(mktemp -d "${RUNNER_TEMP:?}/chatto-play.XXXXXX")"
# The runner is disposable. Remove credentials on success, failure, or signal.
trap 'rm -rf "$work"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

sign_bundle() {
  require ANDROID_UPLOAD_KEYSTORE_BASE64 ANDROID_UPLOAD_KEYSTORE_PASSWORD \
    ANDROID_UPLOAD_KEY_ALIAS ANDROID_UPLOAD_KEY_PASSWORD ANDROID_VERSION_NAME ANDROID_VERSION_CODE
  printf '%s' "$ANDROID_UPLOAD_KEYSTORE_BASE64" | base64 --decode > "$work/upload.jks"
  (
    export ANDROID_UPLOAD_KEYSTORE="$work/upload.jks"
    cd apps/mobile/android
    ./gradlew --quiet bundleRelease \
      "-PchattoVersionCode=$ANDROID_VERSION_CODE" "-PchattoVersionName=$ANDROID_VERSION_NAME"
  )
}

# Exchange a signed service account assertion for an access token.
# See https://developers.google.com/identity/protocols/oauth2/service-account.
authorize() {
  local token_uri now header claims signature
  base64url() { openssl base64 -A | tr '+/' '-_' | tr -d '='; }
  printf '%s' "$PLAY_SERVICE_ACCOUNT_JSON" > "$work/account.json"
  jq -r .private_key "$work/account.json" > "$work/account.pem"
  token_uri="$(jq -r .token_uri "$work/account.json")"
  now="$(date +%s)"
  header="$(printf '{"alg":"RS256","typ":"JWT"}' | base64url)"
  claims="$(jq -cn --arg iss "$(jq -r .client_email "$work/account.json")" --arg aud "$token_uri" \
    --argjson iat "$now" --argjson exp "$((now + 600))" \
    '{iss: $iss, scope: "https://www.googleapis.com/auth/androidpublisher", aud: $aud, iat: $iat, exp: $exp}' |
    base64url)"
  signature="$(printf '%s.%s' "$header" "$claims" | openssl dgst -sha256 -sign "$work/account.pem" | base64url)"
  # Pass the assertion and the token through stdin and a file, not process arguments.
  printf '%s.%s.%s' "$header" "$claims" "$signature" |
    curl -sS --fail-with-body "$token_uri" \
      --data-urlencode 'grant_type=urn:ietf:params:oauth:grant-type:jwt-bearer' \
      --data-urlencode 'assertion@-' |
    jq -r '"Authorization: Bearer " + .access_token' > "$work/auth"
}

play() { curl -sS --fail-with-body -H "@$work/auth" "$@"; }

upload_bundle() {
  require PLAY_SERVICE_ACCOUNT_JSON ANDROID_VERSION_NAME ANDROID_VERSION_CODE
  if [[ ! -f "$bundle" ]]; then
    echo '::error::Sign the bundle first.'
    exit 1
  fi
  authorize
  local edit highest release
  # Google rejects a POST without a body length.
  edit="$(play -X POST -H 'Content-Type: application/json' --data '{}' "$api/edits" | jq -r .id)"
  # A retry of an older run must not go below a code that testers can have.
  highest="$(play "$api/edits/$edit/tracks" |
    jq '[.tracks[]?.releases[]?.versionCodes[]? | tonumber] | max // 0')"
  if (( ANDROID_VERSION_CODE <= highest )); then
    echo "::error::Version code ${ANDROID_VERSION_CODE} is not above ${highest}, which Google Play already has. Start a new run."
    play -X DELETE "$api/edits/$edit" > /dev/null || true
    exit 1
  fi
  play -X POST -H 'Content-Type: application/octet-stream' --data-binary "@$bundle" \
    "$upload_api/edits/$edit/bundles?uploadType=media" > /dev/null
  release="$(jq -cn --arg name "$ANDROID_VERSION_NAME" --arg code "$ANDROID_VERSION_CODE" \
    '{track: "internal", releases: [{name: $name, versionCodes: [$code], status: "completed"}]}')"
  play -X PUT -H 'Content-Type: application/json' --data "$release" \
    "$api/edits/$edit/tracks/internal" > /dev/null
  # Do not cancel changes that Google is reviewing. Retry after the review.
  play -X POST --data '' "$api/edits/$edit:commit?changesInReviewBehavior=ERROR_IF_IN_REVIEW" > /dev/null
  printf '%s\n' '- Release committed to the internal testing track. Check Play Console for its processing status.' >> "${GITHUB_STEP_SUMMARY:-/dev/null}"
}

case "${1:-}" in
  bundle) sign_bundle ;;
  upload) upload_bundle ;;
  *)
    echo 'Usage: publish-play.sh bundle|upload' >&2
    exit 2
    ;;
esac
