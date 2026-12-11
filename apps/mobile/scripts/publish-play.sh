#!/usr/bin/env bash
# Sign an Android App Bundle with the Play upload key and release it to the
# internal testing track. Run only on an ephemeral CI runner, after
# mobile-android-sync, through `mise mobile-android-publish`.
set -euo pipefail
umask 077

package='eu.chattocorp.chatto.mobile'
api="https://androidpublisher.googleapis.com/androidpublisher/v3/applications/$package"
upload_api="https://androidpublisher.googleapis.com/upload/androidpublisher/v3/applications/$package"

for variable in ANDROID_UPLOAD_KEYSTORE_BASE64 ANDROID_UPLOAD_KEYSTORE_PASSWORD \
  ANDROID_UPLOAD_KEY_ALIAS ANDROID_UPLOAD_KEY_PASSWORD PLAY_SERVICE_ACCOUNT_JSON \
  ANDROID_VERSION_NAME ANDROID_VERSION_CODE RUNNER_TEMP; do
  if [[ -z "${!variable:-}" ]]; then
    echo "::error::Required setting ${variable} is missing."
    exit 1
  fi
done

work="$(mktemp -d "$RUNNER_TEMP/chatto-play.XXXXXX")"
# The runner is disposable. Remove credentials on success, failure, or signal.
trap 'rm -rf "$work"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

printf '%s' "$ANDROID_UPLOAD_KEYSTORE_BASE64" | base64 --decode > "$work/upload.jks"
export ANDROID_UPLOAD_KEYSTORE="$work/upload.jks"
(cd apps/mobile/android && ./gradlew --quiet bundleRelease \
  "-PchattoVersionCode=$ANDROID_VERSION_CODE" "-PchattoVersionName=$ANDROID_VERSION_NAME")
bundle='apps/mobile/android/app/build/outputs/bundle/release/app-release.aab'

# Exchange a signed service account assertion for an access token.
# See https://developers.google.com/identity/protocols/oauth2/service-account.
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
token="$(curl -sS --fail-with-body "$token_uri" \
  --data-urlencode 'grant_type=urn:ietf:params:oauth:grant-type:jwt-bearer' \
  --data-urlencode "assertion=$header.$claims.$signature" | jq -r .access_token)"
# Keep the token out of process arguments.
printf 'Authorization: Bearer %s\n' "$token" > "$work/auth"
play() { curl -sS --fail-with-body -H "@$work/auth" "$@"; }

edit="$(play -X POST "$api/edits" | jq -r .id)"
play -X POST -H 'Content-Type: application/octet-stream' --data-binary "@$bundle" \
  "$upload_api/edits/$edit/bundles?uploadType=media" > /dev/null
release="$(jq -cn --arg name "$ANDROID_VERSION_NAME" --arg code "$ANDROID_VERSION_CODE" \
  '{track: "internal", releases: [{name: $name, versionCodes: [$code], status: "completed"}]}')"
play -X PUT -H 'Content-Type: application/json' --data "$release" \
  "$api/edits/$edit/tracks/internal" > /dev/null
play -X POST "$api/edits/$edit:commit" > /dev/null
printf '%s\n' '- Release committed to the internal testing track. Check Play Console for its review and rollout status.' >> "$GITHUB_STEP_SUMMARY"
