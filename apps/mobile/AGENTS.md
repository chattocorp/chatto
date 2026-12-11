# Instructions for Agents Working in `apps/mobile/`

This file applies to the experimental Capacitor shells for iOS and Android.
Read [ADR-099](../../docs/adr/ADR-099-capacitor-mobile-client.md),
[FDR-048](../../docs/fdr/FDR-048-chatto-mobile.md), and the
[README](README.md) before you change a shell.

## Native Shell Review Checklist

Check these points in every review of a native shell change. Read the pinned
Capacitor sources in `node_modules/@capacitor/android` and
`node_modules/@capacitor/ios`. Do not rely on the Capacitor documentation alone.

- **Bridge exposure.** Find each JavaScript interface, message listener, and
  script message handler that the shell or Capacitor registers. Third-party
  frames, such as video embeds, must not reach native code. On Android,
  Capacitor falls back to `addJavascriptInterface`, which all frames can call.
  Some core plugins, such as `CapacitorCookies`, register interfaces even when
  they are disabled.
- **Origin and frame checks.** Each native message handler must accept only the
  bundle origin and, where applicable, only the main frame.
- **External handoff.** A sign-in page or other trusted page must open in a
  browser that the shell chose explicitly. An unbound `ACTION_VIEW` intent can
  open an App Links handler or another app.
- **Insets.** Find the inset path for each supported WebView version. On
  Android, WebView 140 and later pass the system bar insets to CSS. Earlier
  versions use native padding. The page or the shell must reserve each inset
  that the shared layout does not reserve: top, sides, and bottom.
- **Platform versions.** Check behavior on the oldest supported OS version
  (Android `minSdkVersion`, iOS deployment target), not only on the emulator.
  Edge-to-edge drawing, launch-screen icons, and system bar colours differ
  between versions.
- **Lifecycle.** Check that native timers survive deep sleep, and that a
  return to the app without a result ends a pending native call.

Record each point that you could not check on a device or emulator in the PR.
