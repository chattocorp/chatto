# ADR-099: Package Chatto Mobile with Capacitor

**Date:** 2026-09-19

**Status:** Accepted

## Context

Chatto Desktop already bundles the shared frontend. Mobile needs the same
multi-server client with access to system authentication and, later, native
notification and call services. Calls must eventually continue when the phone
is locked. This first implementation focuses on the client shell and sign-in.

## Decision

Use Capacitor for experimental iOS and Android shells under `apps/mobile/`.
Bundle the shared static frontend. iOS serves it at `capacitor://localhost`;
Android serves it at `https://localhost`. Do not embed a Chatto server or load
remote application code.

Extend ADR-072's capability pattern to native system authentication. A focused
frontend adapter detects the `ChattoAuthorization` plugin. The iOS plugin owns
one five-minute `ASWebAuthenticationSession`; the frontend owns PKCE, callback
state validation, token exchange, and the existing per-server session records.
The verifier remains in memory. App termination requires a new sign-in attempt.

Android has no system authentication session that works with every browser.
The Android plugin opens the authorization page in a Custom Tab. An intent
filter on the main activity receives the callback scheme. The plugin accepts
only the exact callback while an attempt is active. A return to the app
without a callback cancels the attempt. The five-minute limit is the same.
PKCE protects the code if a different app registers the same scheme.

Both platforms use the same client identity and callback. The server does not
need a change for Android, because its token and API endpoints accept
cross-origin requests from any origin.

Register `eu.chattocorp.chatto.mobile` as a built-in public OAuth client with the exact
callback `eu.chattocorp.chatto.mobile:/oauth/callback`. Keep server consent, client policy,
and PKCE checks. This is an additive registration; older servers do not know it.

Use the persistent webview store for prototype credentials. A native credential
store requires a separate lifecycle design before production hardening.
Android excludes all app data from cloud backup and device transfer, so
renewable sessions do not leave the device. Do not
add background modes until native code implements their intended behaviour.
Native call ownership and push delivery remain separate follow-up decisions.

## Consequences

Browser, desktop, and mobile reuse the same application UI and server session
logic. iOS uses system WebKit and Android uses the system WebView, so webview
limitations remain. Android WebView updates come through the Play Store,
independently of the app. Native media can
be added without replacing the shared UI. The mobile runtime has no backend,
NATS resources, or new persisted domain protocol.

Mobile sign-in requires an updated server and HTTPS. Browser and desktop sign-in
remain unchanged. Xcode and a Simulator runtime are needed for local iOS
verification; physical-device installation also needs development signing.
Android builds need a JDK, which mise installs for the Android tasks only, and
the Android SDK. TestFlight uploads use signed Xcode archives. Google Play
internal testing uploads use app bundles signed with an upload key; Play App
Signing holds the app signing key. FDR-048 describes both automated upload
workflows. Public App Store and Google Play distribution remain deferred.
