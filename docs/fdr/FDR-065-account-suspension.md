# FDR-065: Account Suspension

**Status:** Proposed
**Last reviewed:** 2026-12-02

## Overview

An operator can suspend an account: a deactivation with an end time. It is a server safety tool of the moderation epic [#2275](https://github.com/chattocorp/chatto/issues/2275) and covers [#998](https://github.com/chattocorp/chatto/issues/998). Nothing in this record is implemented. When the decisions are made, this record changes to **Planned** and describes only the selected design. When it ships, its behavior moves into FDR-018.

## Current Behavior

- **Account deactivation (FDR-018).** A holder of `admin.view-users` and `user.manage-accounts` can deactivate another account. Deactivation blocks sign-in, invalidates sessions, and closes realtime connections. A fixed check at the start of each human permission resolution denies every permission, so bot owner ceilings and call reconciliation honor it. Data, roles, and memberships stay. Owners and the administrator themselves cannot be deactivated. Reactivation permits new sign-ins; old sessions stay invalid.
- **Room suspension (FDR-019, decisions 7 and 9).** The system compares an optional end time with the current time at each check, so expiry needs no background work and stays correct after a restart. The Moderation page lists active room suspensions.
- **Background jobs (ADR-123, FDR-056).** A job can wait for a start time (`Spec.NotBefore`) before its first attempt. A JetStream message schedule holds the job until that time. A scheduled job cannot be cancelled.

## Proposed Behavior

- The deactivation dialog gets **Until**: a date and time, or "until reactivated". A deactivation with an end time shows as **Suspended until …** in server administration.
- The administrator enters a required internal reason and an optional note for the user.
- During the suspension, the behavior is the behavior of deactivation: no sign-in, no sessions, no bots of the account, no access. Data, roles, and memberships stay.
- When the user tries to sign in and the credentials are correct, the sign-in page shows the note for the user and the end time. Incorrect credentials show the normal error, so the page tells nothing to someone without the password.
- At the end time, the account is active again, and the user signs in again.
- The Moderation page lists active suspensions together with room suspensions.

## Open Decisions

### 1. Build it, and when

**Recommendation:** Yes, in 0.7.0. It is an end time on an existing feature.

### 2. End time on deactivation or a separate state

- **A: an optional end time on deactivation.** All deactivation behavior applies.
- **B: a separate "suspended" state** in which the user can sign in and sees only a suspension screen, as #998 first proposed.

**Recommendation:** Option A. A suspension is a temporary deactivation. Option B needs a new restricted session mode in every client.

### 3. What happens at the end time

- The comparison of the end time with the current time is the authority, on each replica and after each restart. No in-process timer is needed.
- At the end time, a scheduled job appends a durable "suspension ended" fact. It updates the deactivation flag on public profiles and the DM notices for other members. A repeated job has no effect.
- The JOBS queue has an optional "not before" time for this (ADR-123). Delayed crypto-shredding (FDR-066), report evidence retention (FDR-068), and delayed message erasure (FDR-069) use the same function.

**Recommendation:** Read-time comparison as the authority, and a scheduled job for the "ended" fact, with the "not before" time of `pkg/jobs`.

### 4. Reason and note

- The internal reason and the note for the user are personal data about the user. Encrypt them with the user's user-PII key, so that account deletion erases them (ADR-007).
- Holders of `user.manage-accounts` see the reason. The user sees only the note and the end time. Logs and job payloads contain only opaque IDs and times.

**Recommendation:** Use these rules.

### 5. Moderator mutes and timeouts (#460)

**Decided:** not planned. [#460](https://github.com/chattocorp/chatto/issues/460) proposed room mutes and server-wide timeouts that moderators apply. Room removal with a room suspension (FDR-019) covers the room case, and a suspension covers the server case. #460 is closed.

## Gates

- `user.manage-accounts` (exists) — suspend and reactivate an account. No new permission.

## Related

- **ADRs:** ADR-007, ADR-123
- **FDRs:** FDR-018, FDR-019, FDR-038, FDR-056, FDR-066, FDR-068, FDR-069
