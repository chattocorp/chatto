# FDR-063: Server Safety

**Status:** Proposed
**Last reviewed:** 2026-12-02

## Overview

Server safety tools let operators protect the whole server against an account or an attack: **deactivate** an account, **remove** a member from a room, **suspend** an account for a time, **delay crypto-shredding** after account deletion, and put the server into **emergency lockdown**. This record is part of the moderation epic [#2275](https://github.com/chattocorp/chatto/issues/2275) and covers [#998](https://github.com/chattocorp/chatto/issues/998), [#2276](https://github.com/chattocorp/chatto/issues/2276), and [#258](https://github.com/chattocorp/chatto/issues/258). Deactivation and room removal exist. For each new feature this record gives the approach options, whether to build it, and a release. Nothing new is implemented. When the decisions are made, this record changes to **Planned** and describes only the selected design.

Member tools are in [FDR-062: Personal Safety](FDR-062-personal-safety.md). Reports are in [FDR-064: Content Safety](FDR-064-content-safety.md).

## Current Behavior

- **Account deactivation (FDR-018).** A holder of `admin.view-users` and `user.manage-accounts` can deactivate another account. Deactivation blocks sign-in, invalidates sessions, and closes realtime connections. A fixed check at the start of each human permission resolution denies every permission, so bot owner ceilings and call reconciliation honor it. Data, roles, and memberships stay. Owners and the administrator themselves cannot be deactivated. Reactivation permits new sign-ins.
- **Room removal and room suspension (FDR-019, decisions 7 and 9).** A holder of `room.remove-member` removes a member from a channel room with a reason. An optional room suspension, with an optional end time, blocks rejoining. The system compares the end time with the current time at each check, so expiry needs no background work. The Moderation page lists active room suspensions.
- **Account deletion (FDR-018, decision 4; ADR-007).** A durable shredding request makes all projections fail closed at once. A durable job then destroys the user's keys at once. The request cannot be reversed.
- **Registration admission (FDR-036, FDR-020).** `server.manage` selects open or invitation-only account creation. The setting applies to email registration and SSO provisioning.
- **Background jobs (ADR-123, FDR-056).** The JOBS queue has no scheduling: a job cannot wait until a set time before its first attempt. Version 1 also has no cancellation.

## Features

### Deactivate an account (exists)

No change is proposed. FDR-064 adds **Deactivate author** as an action from a report.

### Remove a member from a room (exists)

No change is proposed. FDR-064 adds **Remove from room** as an action from a report.

### Suspend an account (#998)

A suspension is a deactivation with an end time.

- The deactivation dialog gets **Until**: a date and time, or "until reactivated". A deactivation with an end time shows as **Suspended until …** in server administration.
- The administrator enters a required internal reason and an optional note for the user.
- During the suspension, the behavior is the behavior of deactivation: no sign-in, no sessions, no bots of the account, no access. Data, roles, and memberships stay.
- When the user tries to sign in and the credentials are correct, the sign-in page shows the note for the user and the end time. Incorrect credentials show the normal error, so the page tells nothing to someone who does not know the password.
- At the end time, the account is active again. The user signs in again. Old sessions stay invalid, as for reactivation.
- The Moderation page lists active suspensions together with room suspensions.

### Delay crypto-shredding (#2276)

Today a deletion is final at once. A delay gives a time in which an operator can undo a deletion: after a mistake, after a deletion by someone who took over the account, or while a report about the account is open.

- The operator sets **Deletion delay** in server configuration: 0 to 30 days. The default is 0, which is the current behavior.
- With a delay, an account deletion deactivates the account at once and schedules the deletion for the end of the delay. The existing deletion protocol (ADR-007) runs unchanged at that time.
- During the delay, the account is a deactivated account. Its messages stay visible, as for every deactivated account. The login and email addresses stay claimed.
- A holder of `user.delete-any` can cancel the deletion, which reactivates the account, or run it at once with **Delete now**.
- The deletion dialog states the delay: "Your account will be deleted on …. Until then, an administrator can restore it."

### Emergency lockdown (#258)

During a spam wave, a compromised account, or a vulnerability, the safest first step is to stop writes until the operator understands the problem.

- A holder of `server.lockdown` starts the lockdown from server administration, with a confirmation, a required internal reason, and an optional public message. Only a holder of the same permission ends it.
- During the lockdown:
  - **Blocked for all members and bots:** new accounts (registration and SSO provisioning), root messages, thread replies, edits, attachments, reactions, echoes, pins, room creation, room and server invitations, new DMs, starting calls, profile changes, and incoming webhooks.
  - **Allowed:** reads, leaving rooms, deleting own messages, account settings, account deletion, joining existing calls, and all moderation actions for holders of their permissions.
  - **Exempt:** holders of `server.lockdown` can still post, so that they can inform the members.
- Every member sees a banner with the public message, or "This server is in lockdown" when there is none. The composer shows that posting is not available.
- Start and end are durable facts with the operator and the time, and the audit log shows them. The lockdown stays in force after a restart and on every replica.

### Not proposed: moderator mutes and timeouts (#460)

#460 proposed room mutes and server-wide timeouts that moderators apply. They are not in this record. Room removal with a room suspension covers the room case, and a suspension covers the server case. Close #460, or keep it for a later release.

## Open Decisions

### 1. Build these features?

| Feature                  | Build? | Release     | Why                                                                               |
| ------------------------ | ------ | ----------- | --------------------------------------------------------------------------------- |
| Suspension               | Yes    | 0.7.0       | Small: an end time on deactivation.                                               |
| Emergency lockdown       | Yes    | 0.7.0       | High value for a server under attack, and contained work.                         |
| Delayed crypto-shredding | Yes    | After 0.7.0 | It changes what account deletion means for members, and it needs JOBS scheduling. |

**Recommendation:** As in the table.

### 2. Suspension: end time on deactivation or a separate state

- **A: an optional end time on deactivation.** The deactivation check compares the end time with the current time, as room suspensions do. All existing deactivation behavior applies.
- **B: a separate "suspended" state** in which the user can sign in and see only a suspension screen, as #998 first proposed.

**Recommendation:** Option A. It is a temporary deactivation, so it reuses deactivation completely. Option B needs a new restricted session mode in every client.

### 3. Suspension: what happens at the end time

- The comparison of the end time with the current time is the authority, on each replica and after each restart. No in-process timer is needed.
- At the end time, a scheduled job appends a durable "suspension ended" fact. It updates the deactivation flag on public profiles and the DM notices for other members, which otherwise show "deactivated" until they read the profile again. A repeated job has no effect.
- The JOBS queue needs an optional "not before" time for this. This is an additive change to the job facts in `pkg/jobs`. Delayed crypto-shredding and evidence retention (FDR-064) need the same change.

**Recommendation:** Read-time comparison as the authority, and a scheduled job for the "ended" fact. Add "not before" to `pkg/jobs`.

### 4. Suspension: reason and note

- The internal reason and the note for the user are personal data about the user. Encrypt them with the user's user-PII key, so that account deletion erases them (ADR-007).
- Holders of `user.manage-accounts` see the reason. The user sees only the note and the end time. Logs and job payloads contain only opaque IDs and times.

**Recommendation:** Use these rules.

### 5. Delayed crypto-shredding: what happens during the delay

- **A: deactivate during the delay.** The account becomes a deactivated account. Messages stay visible until the deletion runs. A cancel reactivates the account. The deletion protocol of ADR-007 does not change: it only starts later.
- **B: hide at once, shred later.** The account and its messages disappear at once, as today, but the keys stay. A cancel makes them visible again. This needs a reversible version of the shredding request, which changes the privacy boundary of ADR-007.
- **C: delay only the key destruction.** Everything else stays as today. Nothing can read the content during the delay, so the delay gives no undo and no evidence. It only keeps keys longer.

**Recommendation:** Option A. It gives a real undo with the existing deactivation and deletion mechanics. The deletion dialog and the privacy information of the server must state the delay, because messages stay visible during it. The maximum of 30 days keeps erasure without undue delay.

### 6. Delayed crypto-shredding: scope

- The delay applies to self-deletion and to deletion by an administrator. An administrator can choose **Delete now**, for example for a spam account.
- A cancelled deletion stays cancelled. The scheduled job checks that the deletion is still pending, because JOBS version 1 cannot cancel a job.
- A bot owner's deletion deletes the owner's bots at the same time, as today.

**Recommendation:** Use these rules.

### 7. Lockdown: where the block runs

- **A: in each command.** Each write checks the lockdown state.
- **B: one fixed pre-check at the start of permission resolution, as for deactivation,** for the permission-gated writes. Separate checks only for the writes that permissions do not gate: edits by the author, profile changes, registration, and incoming webhooks.

**Recommendation:** Option B. Most writes are permission-gated, so one check covers every transport: the API, bots, MCP, and webhooks. A new permission needs one entry in a fixed list of blocked permissions, and a test fails when a new permission is not classified.

### 8. Lockdown: a write that races with the start

A write that finished its authorization just before the lockdown fact can still commit. This is the same rule as for a permission change during a write (FDR-004).

**Recommendation:** Accept this short window. A stream-wide guard for every write would slow all writes for a rare case.

### 9. Lockdown: permission

- A new `server.lockdown` permission at server scope. Fresh servers grant it to `admin`, a protected role, so it needs privileged mode. Upgraded servers get the same grant once (ADR-113).
- Alternative: use `server.manage`. Then on-call staff need full server configuration to stop an attack.

**Recommendation:** A new `server.lockdown` permission.

## Gates

- `user.manage-accounts` (exists) — deactivate, suspend, and reactivate an account.
- `room.remove-member` (exists) — remove a member from a channel room, with an optional room suspension.
- `user.delete-any` (exists) — cancel a delayed deletion, or delete at once.
- `server.manage` (exists) — set the deletion delay.
- `server.lockdown` (proposed) — start and end an emergency lockdown, and post during it.

## Related

- **ADRs:** ADR-007, ADR-052, ADR-105, ADR-113, ADR-123
- **FDRs:** FDR-004, FDR-018, FDR-019, FDR-020, FDR-021, FDR-036, FDR-038, FDR-046, FDR-056, FDR-062, FDR-064

## Open Questions

- Should a lockdown be able to end automatically at a set time? Not proposed: an operator should end it on purpose.
- Should a lockdown be possible for one room group only?
