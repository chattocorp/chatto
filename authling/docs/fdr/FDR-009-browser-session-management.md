# FDR-009: Browser Session Inventory

**Status:** Experimental
**Last reviewed:** 2026-12-02

## Overview

Administrators can see the active Authling browser sessions of an account on
its administration page. People do not see or manage their own session list.
Authling deliberately does not collect browser names, IP addresses, or
locations to make the list more descriptive.

## Behavior

- The administration page of an account at `/admin/accounts/{id}` lists every
  currently valid first-party browser session of that account, the most
  recently active first. The page has no session actions.
- Each row shows when the session started, when it was last active, and its
  absolute expiry. Activity can be several minutes behind because session
  touches are deliberately rate-limited.
- The account page has no Sessions tab. `/account/sessions` redirects to
  `/account`. A person ends the current browser session with Sign out. To end
  every other browser session, a person changes the password
  ([FDR-008](FDR-008-signed-in-password-change.md)).
- Session inventory survives Authling process restarts by rebuilding from
  authoritative runtime state. It is not a durable authentication history.

## Design Decisions

### 1. Materialize one process-wide account index

**Decision:** Each Authling process maintains one filtered watcher over browser
session records in `AUTHLING_RUNTIME_STATE`. It materializes account-to-session
and session-key reverse indexes in memory. The encrypted KV records remain the
only authoritative session state.

**Why:** Bearer-derived session keys are intentionally non-enumerable by
account. A single watcher makes account-scoped reads cheap without request-time
bucket scans, repeated decryption, per-request watchers, or a second persisted
source of truth. Replaying the latest KV value for each key reconstructs the
entire disposable index after restart.

**Tradeoff:** Every replica holds metadata for all live browser sessions. The
index is bounded by the 90-day absolute session lifetime, and Authling must
replay it before becoming ready.

### 2. Show sessions only to administrators

**Decision:** Only the administration page of an account shows its sessions.
The account page has no session list and no remote sign-out. The earlier
Sessions tab, its revocation forms, and its opaque `ses_` form identifiers are
removed.

**Why:** Without browser names or locations, the list told people little that
they could act on, and most people have one browser session. Administrators
need the data to understand an account's activity. Password change already
ends every other browser session.

**Tradeoff:** A person cannot end one specific other browser. To remove access
from a lost device, the person changes the password, which also signs out every
other browser. Administrators cannot end sessions either.

### 4. Minimize session metadata

**Decision:** The inventory exposes only lifecycle timestamps and whether a
session is current. Authling does not retain user agents, device labels, raw IP
addresses, or inferred locations. Sign-ins and sign-outs are recorded in the
account's history ([FDR-015](FDR-015-administration.md)) with their time and
method only.

**Why:** Device and network metadata is personal data, is often inaccurate,
and is not required for authoritative revocation. A deliberately modest list
provides the security control without expanding Authling's identity-data
footprint.

**Tradeoff:** People must distinguish other sessions by their timestamps. A
future device-description feature would require a separate privacy and
retention decision.

## Security and Failure Behavior

- The page requires a current administrator check
  ([FDR-015](FDR-015-administration.md)). The account comes from the URL; an
  unknown, malformed, or deleted account ID returns 404 only to
  administrators.
- Rows contain only lifecycle timestamps. No browser bearer, internal KV key,
  IP address, or user agent enters the page.
- Malformed or undecryptable runtime records cannot authenticate and are
  omitted from the inventory. A watcher startup failure prevents readiness; a
  later watcher failure terminates the required runtime model.
- Session creation, activity touches, and logout wait for their own KV
  revisions when the inventory is running.
- No browser bearer, internal KV key, account identifier, timestamp, IP
  address, or user agent is written to logs by this feature.

## Compatibility

The change removes the account-page session controls and adds no
encrypted-record or cookie-format change. `POST /account/sessions/revoke` and
`POST /account/sessions/revoke-others` no longer exist.

This does not make every historical session valid under current authentication
rules. Records without authentication time fail closed and require fresh
login; [FDR-003](FDR-003-local-login-and-browser-sessions.md#compatibility)
defines the session and authentication-freshness upgrade requirements.

## Limitations

- Session rows do not identify a browser, device, IP address, or location.
- Neither people nor administrators can end one specific other browser.
- The durable sign-in history contains only password sign-ins, sign-ins after
  a password reset, and explicit sign-outs. Signup, password change, and
  email change also start sessions; the history shows those actions instead.
- OIDC token revocation and relying-party logout remain separate protocol
  features.

## Related

- **ADRs:** [ADR-001](../adr/ADR-001-event-sourced-nats-architecture.md),
  [ADR-002](../adr/ADR-002-hierarchical-keys-and-cryptographic-erasure.md),
  [ADR-003](../adr/ADR-003-server-rendered-templ-ui.md)
- **Features:** [FDR-003](FDR-003-local-login-and-browser-sessions.md),
  [FDR-006](FDR-006-password-reset.md),
  [FDR-007](FDR-007-verified-email-change.md),
  [FDR-008](FDR-008-signed-in-password-change.md),
  [FDR-015](FDR-015-administration.md)
