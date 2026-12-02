# FDR-009: Browser Session Inventory

**Status:** Retired
**Last reviewed:** 2026-12-02

## Overview

Authling used to list an account's active browser sessions: first on the
account page, where a person could sign out other browsers, and later only on
the account's administration page. Both lists are removed. The account's
Activity panel ([FDR-015](FDR-015-administration.md)) shows sign-ins and
sign-outs instead.

## Retired Behavior

The following behavior is no longer available:

- the Sessions tab at `/account/sessions`, which now redirects to `/account`;
- `POST /account/sessions/revoke` and `POST /account/sessions/revoke-others`,
  and the opaque `ses_` form identifiers they used;
- the browser sessions table on `/admin/accounts/{id}`; and
- the process-wide session inventory: one watcher over all session records in
  `AUTHLING_RUNTIME_STATE`, an in-memory account index, its readiness gate, and
  the wait for that index after every session write.

## Current Behavior

- Browser sessions remain encrypted, expiring records in
  `AUTHLING_RUNTIME_STATE` ([FDR-003](FDR-003-local-login-and-browser-sessions.md)).
  Authling does not enumerate them.
- A person ends the current browser session with Sign out. Password change
  ends every other session ([FDR-008](FDR-008-signed-in-password-change.md)).
- Sign-ins and sign-outs are recorded as account events with their time and
  method only. Authling stores no user agent, device label, IP address, or
  location.

## Rationale

Without browser names or locations, a session list told people and
administrators little that they could act on. The Activity panel answers the
same questions from durable events. Removing the inventory also removes a
watcher over every session record, an in-memory copy of all live sessions in
each replica, and a wait on every session write.

## Compatibility

The removal changes no stored data. Session records and cookies are unchanged.

## Related

- **ADRs:** [ADR-001](../adr/ADR-001-event-sourced-nats-architecture.md)
- **Features:** [FDR-003](FDR-003-local-login-and-browser-sessions.md),
  [FDR-008](FDR-008-signed-in-password-change.md),
  [FDR-015](FDR-015-administration.md)
