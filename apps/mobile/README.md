# Chatto Mobile

Experimental iOS and Android client. Capacitor embeds the shared static
frontend without a Chatto backend. Native push and native calls are deferred.

## Build and run on iOS

Install Xcode with an iOS Simulator runtime. From the repository root:

```sh
mise mobile-ios-build
mise mobile-ios-open
```

`mobile-ios-build` builds the frontend, copies its SPA shell and assets into the
iOS project, and builds an unsigned Simulator app under
`.context/mobile-ios-build/Build/Products/Debug-iphonesimulator/Chatto.app`.
`mobile-ios-open` refreshes the bundle and opens Xcode. Choose an iPhone Simulator
and select Run. For a physical device, select your development team in Xcode's
Signing & Capabilities pane. The project selects the ChattoCorp team by default;
contributors must select a team they can access. Signing secrets are not stored
in this repository.

Run `mise mobile-ios-sync` after frontend changes. Platform commands use the
`mobile-ios-*` and `mobile-android-*` namespaces. The iOS app serves bundled
assets at the stable `capacitor://localhost` origin. Its persistent webview storage owns
server registrations, preferences, and renewable sessions. This prototype does
not add a separate Keychain credential store.

## Build and run on Android

Install the Android SDK, for example with Android Studio or the command-line
tools. Gradle finds it through `ANDROID_HOME`; the tasks use
`~/Library/Android/sdk` when this variable is not set. The Android tasks
install their own JDK through mise. From the repository root:

```sh
mise mobile-android-build
```

`mobile-android-build` builds the frontend, copies it into the Android project,
and builds a debug APK at
`apps/mobile/android/app/build/outputs/apk/debug/app-debug.apk`. Install it on
a running emulator or a connected device:

```sh
adb install -r apps/mobile/android/app/build/outputs/apk/debug/app-debug.apk
```

`mise mobile-android-open` refreshes the bundle and opens Android Studio.
Run `mise mobile-android-sync` after frontend changes. Do not run an iOS and
an Android sync at the same time: both replace `apps/mobile/www`.

The Android app serves bundled assets at the stable `https://localhost`
origin. Sign-in opens a Custom Tab of the default browser. The callback returns
to the app through an intent filter for `eu.chattocorp.chatto.mobile:`. The app
excludes its data from Android backups, so sessions stay on the device. Debug
builds allow WebView remote debugging from `chrome://inspect`.

### Set up an emulator

Install a system image and create a virtual device with `sdkmanager` and
`avdmanager` from the command-line tools, or with Android Studio:

```sh
sdkmanager "platform-tools" "emulator" "system-images;android-36;google_apis;arm64-v8a"
avdmanager create avd -n chatto-pixel -d pixel_8 -k "system-images;android-36;google_apis;arm64-v8a"
```

Check these settings in `~/.android/avd/chatto-pixel.avd/config.ini`:

- `image.sysdir.1` must be relative to the SDK root, for example
  `system-images/android-36/google_apis/arm64-v8a/`. A path that starts with
  `sdk/` stops the emulator from starting.
- Set `hw.keyboard = yes` to type with the computer keyboard. Without it,
  Gboard can show its stylus handwriting bar instead of the keyboard.

The emulator's WebView version controls how Capacitor handles the system bar
insets. Version 140 and later pass them to the page as CSS safe-area insets.
Earlier versions add native padding. Read the version before you test inset
behavior:

```sh
adb shell dumpsys package com.google.android.webview | grep versionName
```

### Inspect the WebView without Android Studio

Debug builds expose a DevTools socket for each app process. Forward it to a
local port, then use `chrome://inspect` or the Chrome DevTools Protocol:

```sh
adb forward tcp:9333 localabstract:webview_devtools_remote_$(adb shell pidof eu.chattocorp.chatto.mobile)
curl -s localhost:9333/json
```

The forward stops working when the app restarts, because the process ID
changes. Remove forwards with `adb forward --remove-all`.

## Connect a server

Use an HTTPS Chatto server that includes the mobile OAuth registration from
[PR #2456](https://github.com/chattocorp/chatto/pull/2456).
Existing releases without that registration cannot complete
mobile sign-in. The client identity is `eu.chattocorp.chatto.mobile`; its only callback is
`eu.chattocorp.chatto.mobile:/oauth/callback`. The iOS system authentication
session or the Android Custom Tab owns sign-in presentation. PKCE, state validation, token exchange, and session
registration remain in the shared frontend. Cancellation does not add a server.
The app does not bypass certificate validation or enable insecure HTTP access.

### Local development

Start `mise dev` in a separate terminal and use the HTTPS server URL that it
prints in the app's Add Server form. Keep that terminal running. The iOS app
contains a frontend bundle; it does not start the development server or load
frontend edits automatically. After frontend changes, run `mise mobile-ios-sync`
and run the app again in Xcode.

The Simulator must trust the certificate authority that issued the local
server certificate. A physical iPhone also needs a server address that it can
reach from its network; `localhost` on the phone refers to the phone itself.
Keep certificate validation enabled on both.

On Android, install that certificate authority as a user certificate on the
emulator or device. Debug builds trust user certificates; release builds do
not. The emulator reaches the host computer at `10.0.2.2`, so the server
certificate must be valid for the address that you enter.

The client contacts only the servers selected by the user and the services
needed by those servers, such as identity providers, asset hosts, and LiveKit.
These systems can see the connecting device's IP address and the data needed
for the requested operation. There is no mobile push gateway or analytics
service in this prototype. Native bridge logging is disabled.

## Automated TestFlight updates

CI starts the `Publish iOS to TestFlight` workflow on each Chatto `v*` tag that
it creates, including prereleases, as a manual run on the tag. It rebuilds the shared frontend, signs an iOS device archive, and
uploads it to App Store Connect. To upload between releases, run the workflow
manually from `main` in GitHub Actions. The selected commit must be reachable
from `main` or a `release-[0-9]*` branch. This workflow is independent of server and
desktop publication; check its result separately.

Before the first run, create the `mobile-testflight` GitHub environment. Limit
its deployment branches and tags to `main`, `release-[0-9]*`, and `v*`. Add required
reviewers if uploads need approval. Store these environment secrets:

| Secret                     | Value                                                                                                                |
| -------------------------- | -------------------------------------------------------------------------------------------------------------------- |
| `IOS_CERTIFICATE_BASE64`   | Base64-encoded Apple Distribution `.p12` certificate with its private key.                                           |
| `IOS_CERTIFICATE_PASSWORD` | Password used to export the `.p12` file.                                                                             |
| `IOS_PROFILE_BASE64`       | Base64-encoded App Store Connect provisioning profile for `eu.chattocorp.chatto.mobile`, made with that certificate. |
| `ASC_API_KEY_BASE64`       | Base64-encoded App Store Connect team API private key (`.p8`).                                                       |
| `ASC_API_KEY_ID`           | ID of that API key.                                                                                                  |
| `ASC_API_ISSUER_ID`        | Issuer ID of that team API key.                                                                                      |

Use an API key with permission to upload builds, such as the App Manager role.
The existing App Store Connect app, certificate, and profile must belong to the
same Apple team. Renew expired certificates and profiles in these secrets.
See [GitHub's certificate setup guide](https://docs.github.com/en/actions/how-tos/deploy/deploy-to-third-party-platforms/sign-xcode-applications).
The workflow uses a temporary keychain and removes the signing files after use.

The app version comes from `apps/frontend/package.json`, without the prerelease
suffix. The build number is `(100 + workflow run number).run attempt.0`.
Retries get a new build number. The workflow fails before the first component
exceeds 9999 or the attempt exceeds 99. When retrying an older run after a newer
upload, start a new manual run instead, so its build number increases. Check the
latest uploaded build before the first automated run or a later manual upload;
manual build numbers must not overtake the automation's range.

The app declares `ITSAppUsesNonExemptEncryption=false` in `Info.plist` to record
the no-non-exempt-encryption answer for each build. The current iOS shell uses
system networking and WebKit cryptography, including Web Crypto for LiveKit's
encrypted calls. Review this declaration when adding or changing cryptographic
implementations or native dependencies. See
[Apple's declaration reference](https://developer.apple.com/documentation/bundleresources/information-property-list/itsappusesnonexemptencryption).

An accepted upload still needs Apple processing. Configure automatic distribution for the internal TestFlight group
in App Store Connect if testers should receive each processed build. External
testing still requires Apple's review. This workflow does not publish to the
public App Store or wait for processing and tester distribution. GitHub sends
the signed app and symbols to Apple; it sends no Chatto server credentials or
member data.

## Automated Play internal testing updates

CI starts the `Publish Android to Play internal testing` workflow on each
Chatto `v*` tag that it creates, including prereleases, as a manual run on the
tag. It rebuilds the shared frontend, builds an Android App Bundle, signs it
with the upload key, and releases it to the internal testing track. To upload
between releases, run the workflow manually from `main` in GitHub Actions. The
selected commit must be reachable from `main` or a `release-[0-9]*` branch. This
workflow is independent of the server, desktop, and TestFlight publication;
check its result separately.

Before the first run:

1. In Play Console, create the app with the package name
   `eu.chattocorp.chatto.mobile` and turn on Play App Signing. Google keeps the
   app signing key. The workflow has only the upload key.
2. Create an upload key outside the repository checkout, and keep a backup
   copy outside GitHub:

   ```sh
   mkdir -m 700 ~/chatto-play
   mise x java@temurin-21.0.13.1+2.0.LTS -- keytool -genkeypair -keystore ~/chatto-play/upload.jks \
     -alias upload -keyalg RSA -keysize 4096 -validity 10000
   ```

3. Upload the first bundle manually in Play Console to the internal testing
   track. Google Play does not accept the first bundle of a new app through the
   API. Build it and sign it with the upload key:

   ```sh
   mise mobile-android-sync
   env ANDROID_VERSION_CODE=1 ANDROID_VERSION_NAME=0.0.0 mise mobile-android-bundle
   mise x java@temurin-21.0.13.1+2.0.LTS -- jarsigner -keystore ~/chatto-play/upload.jks \
     apps/mobile/android/app/build/outputs/bundle/release/app-release.aab upload
   ```

   `jarsigner` asks for the keystore password.

   Upload `apps/mobile/android/app/build/outputs/bundle/release/app-release.aab`
   to the internal testing track and roll out the release. Complete the app
   setup tasks that Play Console shows on the Dashboard until the app is no
   longer a draft, and make sure that the release is available to internal
   testers. While the app is a draft, Google Play accepts only draft releases,
   and the workflow fails.

4. Let the workflow sign in to Google with its GitHub OIDC token. This is
   Workload Identity Federation: no service account key exists that can leak or
   expire. Run these commands in Bash, for example in Google Cloud Shell. Set
   the project first:

   ```bash
   PROJECT_ID=your-project-id
   REPOSITORY_ID=1205013299 # chattocorp/chatto
   ACCOUNT="chatto-play-upload@$PROJECT_ID.iam.gserviceaccount.com"

   gcloud config set project "$PROJECT_ID"
   gcloud services enable androidpublisher.googleapis.com iam.googleapis.com \
     iamcredentials.googleapis.com sts.googleapis.com
   gcloud iam service-accounts create chatto-play-upload
   gcloud iam workload-identity-pools create github --location=global
   gcloud iam workload-identity-pools providers create-oidc chatto-play \
     --location=global --workload-identity-pool=github \
     --issuer-uri=https://token.actions.githubusercontent.com/ \
     --attribute-mapping='google.subject=assertion.sub,attribute.repository_id=assertion.repository_id' \
     --attribute-condition="assertion.repository_id == '$REPOSITORY_ID' && assertion.environment == 'mobile-play' && assertion.job_workflow_ref.startsWith('chattocorp/chatto/.github/workflows/mobile-play.yml@')"
   PROJECT_NUMBER="$(gcloud projects describe "$PROJECT_ID" --format='value(projectNumber)')"
   POOL="projects/$PROJECT_NUMBER/locations/global/workloadIdentityPools/github"
   gcloud iam service-accounts add-iam-policy-binding "$ACCOUNT" \
     --role=roles/iam.workloadIdentityUser \
     --member="principalSet://iam.googleapis.com/$POOL/attribute.repository_id/$REPOSITORY_ID"
   echo "PLAY_SERVICE_ACCOUNT=$ACCOUNT"
   echo "PLAY_WORKLOAD_IDENTITY_PROVIDER=$POOL/providers/chatto-play"
   ```

   Google accepts tokens only from the publish job of this workflow in this
   repository. In Play Console, open Users and permissions, invite the service
   account email, and give it the "Release apps to testing tracks" permission
   for this app only.

5. Create the `mobile-play` GitHub environment. Limit its deployment branches
   and tags to `main`, `release-[0-9]*`, and `v*`. A run on an admitted ref uses
   the workflow of that ref, so only maintainers may create or change these
   refs: protect the branches, and add a tag ruleset that restricts creation,
   update, and deletion of `v*` tags. The same applies to the
   `mobile-testflight` environment. Add required reviewers if uploads need
   approval. Store these environment secrets and variables:

| Name                               | Type     | Value                                             |
| ---------------------------------- | -------- | ------------------------------------------------- |
| `ANDROID_UPLOAD_KEYSTORE_BASE64`   | Secret   | Base64-encoded upload keystore (`upload.jks`).    |
| `ANDROID_UPLOAD_KEYSTORE_PASSWORD` | Secret   | Password of the keystore and its key.             |
| `ANDROID_UPLOAD_KEY_ALIAS`         | Variable | Alias of the upload key, such as `upload`.        |
| `PLAY_SERVICE_ACCOUNT`             | Variable | Service account email, printed in step 4.         |
| `PLAY_WORKLOAD_IDENTITY_PROVIDER`  | Variable | Name of the identity provider, printed in step 4. |

If the upload key is lost or exposed, ask Google Play support to reset it, then
replace the secrets. The app signing key and the installed apps stay the same.
One job builds the unsigned bundle without credentials. A second job, in the
`mobile-play` environment, signs and uploads it. That job runs no build tools
or plugins, and calls the Google APIs with `curl`.

The version name is the full version from `apps/frontend/package.json`,
including a prerelease suffix. The version code is
`workflow run number × 100 + run attempt`. "Re-run all jobs" builds a bundle
with a larger code. "Re-run failed jobs" after a failed upload uses the same
bundle and code again. The upload fails if Google Play already has the same or a
larger code. Start a new run instead. The workflow also fails after 99 attempts
of one run. Codes from a manual upload must stay below the automated range.

The upload does not cancel changes that Google is reviewing. If a review is in
progress, the upload fails; start a new run after the review. When no review is
in progress, the upload also sends all other Play Console changes that are
ready for review, such as a store listing or a production release. While
maintainers prepare such changes in Play Console, add required reviewers to
the `mobile-play` environment. Before an approver allows an upload, they check
the Publishing overview in Play Console.

The release goes to internal testers after Google Play processes it. Add
testers to the internal testing track in Play Console. This workflow does not
publish to closed, open, or production tracks. GitHub sends the signed bundle
to Google; it sends no Chatto server credentials or member data.

## Manual TestFlight updates

1. Check out the code to distribute and run `mise mobile-ios-open`. This rebuilds
   the frontend and copies it into the native project. Xcode alone does not
   rebuild the frontend. Sync also generates a 1024-pixel app icon without an
   alpha channel, as required for upload.
2. In Xcode, select the Chatto target and open General. Set Version to the intended
   release, such as `0.5.0`, and increase Build above the latest uploaded build.
3. Run the app on a physical device to check the changes.
4. Select Any iOS Device (arm64), then Product > Archive.
5. In Organizer, select the new archive, then Distribute App > App Store Connect.
   Use automatic signing and upload the build.
6. In App Store Connect > TestFlight, wait for processing, complete any required
   compliance information, and add test notes. Add the build to the internal
   tester group unless automatic distribution is enabled for that group.

External testing requires TestFlight App Review. Uploading a build does not
publish it on the public App Store. TestFlight builds expire after 90 days.
See [Apple's TestFlight guide](https://developer.apple.com/testflight/).

## Current limits

- No native push notifications, incoming-call integration, or share extension.
- Calls still use the shared web client. Continuing a call with the phone
  locked is a required follow-up, not a supported property of this build.
- No offline message store or in-app updater.
  TestFlight and Google Play manage beta updates.
- Simulator build and launch do not verify physical-device media, authentication
  with real providers, session restoration after an OS eviction, or networking
  across Wi-Fi and mobile data.

See [FDR-048](../../docs/fdr/FDR-048-chatto-mobile.md) and
[ADR-099](../../docs/adr/ADR-099-capacitor-mobile-client.md).
