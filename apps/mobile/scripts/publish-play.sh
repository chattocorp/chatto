#!/usr/bin/env bash
# Release Chatto Mobile for Android to the Google Play internal testing track.
#
#   publish-play.sh sign     Sign the built App Bundle with the upload key.
#   publish-play.sh upload   Release the signed bundle. CI only: the job signs
#                            in to Google with its GitHub OIDC token.
#
# Neither mode runs build code.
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
  require ANDROID_UPLOAD_KEYSTORE_BASE64 ANDROID_UPLOAD_KEYSTORE_PASSWORD ANDROID_UPLOAD_KEY_ALIAS
  printf '%s' "$ANDROID_UPLOAD_KEYSTORE_BASE64" | base64 --decode > "$work/upload.jks"
  # A PKCS12 keystore has one password for the store and its keys.
  jarsigner -keystore "$work/upload.jks" -storepass:env ANDROID_UPLOAD_KEYSTORE_PASSWORD \
    "$bundle" "$ANDROID_UPLOAD_KEY_ALIAS"
}

# Send a request and print the response. Print an error response to stderr:
# callers read or discard stdout.
request() {
  local response
  if ! response="$(curl -sS --fail-with-body "$@")"; then
    printf '%s\n' "$response" >&2
    return 1
  fi
  printf '%s' "$response"
}

# Exchange the GitHub OIDC token of this job for a short-lived access token of
# the service account. No Google key exists. See
# https://docs.cloud.google.com/iam/docs/workload-identity-federation-with-deployment-pipelines.
# Tokens go through files and stdin, not process arguments.
authorize() {
  local audience="//iam.googleapis.com/$PLAY_WORKLOAD_IDENTITY_PROVIDER"
  printf 'Authorization: Bearer %s\n' "$ACTIONS_ID_TOKEN_REQUEST_TOKEN" > "$work/github"
  request -G -H "@$work/github" --data-urlencode "audience=https:$audience" \
    "$ACTIONS_ID_TOKEN_REQUEST_URL" > "$work/oidc.json"
  jq --arg audience "$audience" '{
    grantType: "urn:ietf:params:oauth:grant-type:token-exchange",
    audience: $audience,
    scope: "https://www.googleapis.com/auth/cloud-platform",
    requestedTokenType: "urn:ietf:params:oauth:token-type:access_token",
    subjectTokenType: "urn:ietf:params:oauth:token-type:jwt",
    subjectToken: .value
  }' "$work/oidc.json" |
    request -H 'Content-Type: application/json' --data @- 'https://sts.googleapis.com/v1/token' |
    jq -r '"Authorization: Bearer " + (.access_token // error("no access token"))' > "$work/federated"
  request -H "@$work/federated" -H 'Content-Type: application/json' \
    --data '{"scope": ["https://www.googleapis.com/auth/androidpublisher"], "lifetime": "900s"}' \
    "https://iamcredentials.googleapis.com/v1/projects/-/serviceAccounts/$PLAY_SERVICE_ACCOUNT:generateAccessToken" |
    jq -r '"Authorization: Bearer " + (.accessToken // error("no access token"))' > "$work/auth"
}

play() { request -H "@$work/auth" "$@"; }

upload_bundle() {
  require PLAY_WORKLOAD_IDENTITY_PROVIDER PLAY_SERVICE_ACCOUNT ANDROID_VERSION_NAME \
    ANDROID_VERSION_CODE ACTIONS_ID_TOKEN_REQUEST_URL ACTIONS_ID_TOKEN_REQUEST_TOKEN
  # The code comes from the job that runs build tools. Bash arithmetic can run
  # commands from a value that is not a number.
  if [[ ! "$ANDROID_VERSION_CODE" =~ ^[1-9][0-9]{0,9}$ ]]; then
    echo '::error::ANDROID_VERSION_CODE must be a positive number.'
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
  sign) sign_bundle ;;
  upload) upload_bundle ;;
  *)
    echo 'Usage: publish-play.sh sign|upload' >&2
    exit 2
    ;;
esac
