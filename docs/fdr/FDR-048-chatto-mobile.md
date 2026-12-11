# FDR-048: Chatto Mobile

**Status:** Experimental
**Last reviewed:** 2026-12-11

## Overview

Chatto Mobile is an experimental iOS and Android application that bundles the
shared Chatto client. It connects to independent servers without running a
local backend. The behavior below applies to both platforms unless a heading
or item names one platform.

## Behavior

- The app presents the shared multi-server interface and preferences.
- The native apps default to Flat surface depth. A saved depth choice takes
  precedence. Browser, PWA, and desktop defaults are unchanged.
- The web page paints the top iOS safe area with the client frame colour and
  the bottom safe area with the inner background colour. Native content
  insets are disabled; the shared layout reserves the top inset and
  the iOS shell adds bottom padding for the home indicator.
- The mobile sidebar columns and backdrop start below the toolbar and top
  safe area, and end above the home-indicator safe area.
- The iOS launch screen shows the muted CHATTO wordmark with system light or
  dark colours. The shell keeps this view visible until the bundled HTML has
  had a rendering opportunity, then fades into the web loading screen without
  a minimum display time. Reduced Motion disables the fade. The saved client
  theme takes effect when the web content loads.
- The iOS shell fixes the page scale at 1 to prevent gesture and input-focus
  zoom from cropping the interface. Page zoom is unavailable in this shell.
- The iOS keyboard hides the form-navigation accessory bar. UIKit's keyboard
  layout guide positions the webview above the keyboard during its movement;
  the plugin's delayed frame resizing is disabled. The shared client adapts to
  the smaller viewport so the composer remains visible.
- Native iOS resizing keeps the app and room headers visible. The native
  window follows the web background colour, including behind the keyboard's
  rounded corners. The Safari keyboard workaround does not run in the native
  apps, so Android also keeps the app and room headers visible while the
  keyboard is open.
- On iOS, server sign-in opens the system authentication session. The
  selected server owns sign-in and consent. Cancellation leaves the client in
  place.
- Server registrations and sessions use persistent application webview storage.
- The shared client keeps no chat data in webview storage. It loads chat data
  from the server after it verifies the session. It does not provide offline
  reading or message sending.
- Sign-in requires HTTPS and a server with the mobile client registration.
- Registered servers recover from failed startup discovery or session loading
  through the shared retry loop. Returning to the foreground triggers an
  immediate retry. Network failure does not start a new sign-in flow.
- Android draws the web page edge to edge on all supported versions. The
  shared layout reserves the top inset. The shell reserves the side and
  bottom insets and the keyboard.
- Android needs a version of Android System WebView that can limit native
  calls to the bundled page. With an older WebView, the app does not load the
  page. It tells the user to update Android System WebView.
- The Android launch screen shows the app icon on the system light or dark
  launch colour. The shell keeps it visible until the bundled HTML has had a
  rendering opportunity, or for at most three seconds.
- On Android, the window background and the system bar icons follow the page
  background, also after a theme change. The status bar icons stay readable
  when the app theme differs from the system theme.
- On Android, server sign-in opens a Custom Tab of the default browser. The
  selected server owns sign-in and consent. When the person closes the tab or
  returns to the app without completing sign-in, the attempt ends and the
  client stays in place. An attempt ends after five minutes.
- On both platforms, a cancelled sign-in shows no error. A failed or timed-out
  attempt shows an error.
- The Android icon has a monochrome layer for themed icons.
- Android system Back follows the page history: it closes a modal or returns
  to the previous screen. At the first page, Back leaves the app.
- Android asks for microphone or camera permission when a call or a device
  test first uses that device.
- Android excludes app data, including server sessions, from cloud backup and
  device transfer. After a restore or on a new device, the person signs in
  again.
- This first build has no native push or background-call support. Continuing
  calls with the phone locked remains a requirement for a later stage.
- Android distribution is through local debug builds and Google Play internal
  testing. Chatto release tags trigger an automated upload of a bundle signed
  with the upload key; maintainers can also start one manually. Environment
  approval, when configured, is required before upload. Google Play signs the
  installed app and controls availability to the internal testers. Public
  Google Play distribution is deferred.
- iOS distribution is through local Xcode builds and TestFlight. Chatto release
  tags trigger an automated signed upload; maintainers can also start one
  manually. Environment approval, when configured, is required before upload.
  Apple processing and tester-group settings control availability to testers.
  Public App Store distribution is deferred.

## Design Decisions

### 1. Share the frontend and add narrow native capabilities

**Decision:** Bundle the existing frontend with Capacitor for iOS and
Android. Use native system authentication as the first host capability. On
Android, this is a Custom Tab with a callback intent filter.
Keep the native Flat surface default separate from native capability detection;
it changes presentation and does not grant access to a native operation.
**Why:** This retains the shared interface and session behaviour while allowing
later native media support. See ADR-072 and ADR-099.
**Tradeoff:** WebKit behaviour still applies to the shared interface. Native
integration requires device verification in addition to browser tests.

### 2. Keep the first implementation small

**Decision:** Retain webview session storage. Defer native push, native call
ownership, a native offline store, and public App Store distribution.
**Why:** First establish a working shell and authentication boundary.
**Tradeoff:** This is a development prototype, not a complete mobile release.

## Related

- **ADRs:** ADR-072, ADR-099, ADR-107
- **FDRs:** FDR-016, FDR-023, FDR-034

## Open Questions

- Native media ownership for locked-phone calls, audio routing, and interruptions.
- Credential storage and recovery after OS process termination.
- Native push delivery for independent servers and its privacy boundary.
- Public App Store and Google Play distribution.
