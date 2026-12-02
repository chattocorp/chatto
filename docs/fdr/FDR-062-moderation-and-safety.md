# FDR-062: Moderation and Safety

**Status:** Proposed
**Last reviewed:** 2026-12-02

## Overview

This record collects the open design decisions for the moderation work of milestone 0.7.0 (epic [#2275](https://github.com/chattocorp/chatto/issues/2275)): mutes, timeouts, and server suspension ([#460](https://github.com/chattocorp/chatto/issues/460), [#998](https://github.com/chattocorp/chatto/issues/998)), message reports ([#1003](https://github.com/chattocorp/chatto/issues/1003)), a grace period for message deletion ([#2277](https://github.com/chattocorp/chatto/issues/2277)), and a delay for key shredding ([#2276](https://github.com/chattocorp/chatto/issues/2276)). Each decision has options and one recommendation. Nothing in this record is implemented. When the decisions are made, this record changes to **Planned** and describes only the selected design.

## Current Behavior

These facts are the base for the decisions. Each one comes from a record and the code.

- **RBAC (ADR-052, FDR-001).** The direct user and each named role give their nearest decision (room, then group, then server). Deny wins across these subjects. Each subject is evaluated independently, so a nearer direct-user allow replaces a server-level direct-user deny for that room. A broad deny does not restrict a separate narrow allow, for example `message.post` and `message.post-in-thread`. Owners in privileged mode have the owner override (ADR-105).
- **Account deactivation (FDR-018).** A fixed account-state check before RBAC denies every permission. It also blocks sign-in and closes sessions. Owners cannot be deactivated.
- **Room suspension (FDR-019, decisions 7 and 9).** Separate moderation state, not an RBAC decision. It blocks only rejoining a channel room. The system compares the optional end time with the current time at each check, so expiry needs no background work and is correct after a restart. The Moderation page lists active room suspensions.
- **Message deletion (FDR-004, decision 6; ADR-007).** Deletion appends a retraction at once and starts a durable job that erases the body payload. Moderators cannot restore or read a deleted message.
- **Account deletion (FDR-018, decision 4; ADR-007).** A durable shredding request makes all projections fail closed at once. A durable job then destroys the keys immediately. Key encryption keys are not in backups.
- **Background jobs (FDR-056).** The JOBS queue retries with backoff and supports a deadline. It has no "start not before" time. FDR-056 already lists the scheduling of grace periods as an open question.
- **DMs (FDR-007).** Only participants can read DM content. No moderator permission gives access.

## Open Decisions

### 1. Model for mutes, timeouts, and server suspension

This is the most important decision. It controls how all restrictions in this record work.

**Option A: generated RBAC decisions.** A mute writes a fixed bundle of direct-user denies at room, group, or server scope. A suspension writes a broader bundle, or assigns a restriction role such as `suspended`. Unmute or expiry removes the generated decisions.

- For: no new authorization path. The permission explainer (FDR-024) shows the result without change.
- Against: a nearer direct-user allow replaces a broader direct-user deny for the same subject (ADR-052 names this risk for suspensions). The bundle must list each narrow permission, because a broad deny does not restrict a narrow allow. Generated denies mix with denies that an operator wrote by hand, so unmute cannot know which deny to remove. Expiry must remove stored facts, so it depends on a background job running on time. A restriction role adds role denies that the RBAC model otherwise avoids.

**Option B: separate moderation state.** A restriction is its own durable fact with a scope, an optional end time, a moderator, and a reason. A fixed check at the authorization boundary denies the restricted actions before RBAC runs, as deactivation does. The check compares the end time with the current time, as room suspensions do.

- For: RBAC stays simple and contains only what operators configure. No RBAC decision can bypass a restriction. Expiry is correct after a restart without a job. Unmute removes exactly one fact. The Moderation page extends from room suspensions to all restrictions.
- Against: a second restriction path. The permission explainer and the viewer capabilities must report an active restriction as a fixed reason, as they do for deactivation.

**Expiry with the JOBS queue (both options).** Chatto runs as many processes, so no in-process timer or lock can own an expiry. With option B, the read-time comparison is the authority. A delayed job only appends the "restriction ended" fact and sends the realtime update, so that clients enable the composer again. The JOBS queue needs one additive "not before" time for this. Decisions 4 and 5 can use the same addition.

**Recommendation:** Option B. It keeps RBAC free of generated and restriction-role decisions, and it reuses the room-suspension model that already works. Do not add a `suspended` role.

### 2. Mute, timeout, and suspension semantics

| Action                         | Scope              | Duration        | Blocks                                                                                                        | Keeps                                                |
| ------------------------------ | ------------------ | --------------- | ------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------- |
| Mute                           | Room or room group | Optional        | Root messages, thread replies, attachments, echoes, reactions, pins, call media (voice, camera, screen share) | Read access, room membership, listen-only calls, DMs |
| Timeout                        | Server             | Required, short | The same actions in all rooms and DMs, and starting new DMs                                                   | Read access, sign-in                                 |
| Suspension (#998)              | Server             | Optional        | Reading and all actions in rooms and DMs                                                                      | Sign-in, account settings, account deletion          |
| Deactivation (FDR-018, exists) | Account            | None            | Sign-in and all use                                                                                           | Data and roles                                       |

- A suspended user sees the note for the user and the end time after sign-in. Only holders of the review permission see the moderator note.
- A suspension keeps sign-in, so the user can read the explanation and can still delete their account. This is the difference from deactivation.
- Owners cannot be restricted, and a moderator cannot restrict themselves. This follows the deactivation rule.
- A restriction does not change room membership. Room removal and room suspension stay separate actions.

**Recommendation:** Use the table. A timeout is a server-scope mute with a required end time, not a separate model. Gate mutes with a new `room.mute-member` permission (room and group scope; `moderator` gets it at server scope). Gate timeouts and suspensions with a new server-scope `user.restrict` permission (`admin` gets it by default).

### 3. Report workflow (#1003)

- **Report.** A user reports a message from its context menu and can add a note. One open report per reporter and message. The reported user does not learn who reported.
- **Permissions.** `message.report` (room and DM scope) lets a user report. Fresh servers grant it to `everyone`; operators can deny it. `message.review-reports` (server scope) lets a user see the queue and act. Fresh servers grant it to `moderator` and `admin`.
- **Queue.** Server administration gets a Reports page with open and closed reports. From a report, a reviewer can delete the message, mute, time out, or suspend the author, or dismiss the report. Each action records the reviewer and a reason.
- **DM reports.** A DM participant can report a DM message. The report contains only the reported message and the note, not the conversation. Thus a reviewer sees only what a participant chose to share. Alternative: a separate `message.review-dm-reports` permission. This adds a second queue filter for a small difference.
- **Evidence.** When the report is made, the server keeps a copy of the reported body and the attachment references as evidence. The copy is encrypted with a key that belongs to the report, not to the author. The reporter's note is encrypted with the reporter's key, like a message body. Logs and job payloads contain only opaque IDs.
- **Retention.** The system destroys the report key 90 days after the report closes. A deletion of the author's account does not destroy the evidence of an open report, because the evidence exists to handle abuse. This is a deliberate exception to "account deletion removes all content", and the release notes and privacy text must say so.

**Recommendation:** Use the workflow above with one review permission and the fixed 90-day evidence retention. Make retention configurable only when operators ask for it.

### 4. Grace period for message deletion (#2277)

Today a deletion erases the body at once, so an author can remove content before a moderator sees it. A grace period keeps the body for a time after the retraction. This conflicts with the guarantee in FDR-004 (decision 6) and ADR-007 that deletion means deletion. During the period, the body is in backups, and a user who deletes a message has no immediate erasure.

- **A: no grace period.** Keep the current behavior. The report evidence in decision 3 keeps reported content. Content that the author deletes before a report is lost.
- **B: operator-configured grace period, default zero.** The retraction still hides the message at once for every reader. The erasure job waits until the period ends. During the period, a reviewer can read the retracted body only through a report. The deletion dialog states the period. Account deletion ends the period at once.
- **C: keep only reported content.** Same as A. Decision 3 already does this.

**Recommendation:** Option A for 0.7.0. Report evidence covers the main need and keeps the deletion guarantee. If operators still need option B, add it later with a default of zero and a maximum such as 7 days.

### 5. Key-shredding delay (#2276)

Today the shredding request removes all access at once, and the keys are destroyed immediately after. A delay would only keep the physical keys longer. Nothing in Chatto can read the content during the delay, so the delay gives no evidence and no undo.

- **A: no delay.** Keep the current behavior.
- **B: physical delay only.** Keys stay in the key store for a configured time. The risk of key exposure increases, and there is no gain.
- **C: cancellable deletion window.** The account is hidden for a time and the user or an administrator can cancel the deletion. This needs a reversible request and changes the privacy boundary in ADR-007. It is account recovery, not moderation.

**Recommendation:** Option A. Close #2276 for 0.7.0. If account recovery becomes a goal, record option C in its own FDR and ADR.

## Gates

All gates below are proposals.

- `room.mute-member` — mute a member in a room or room group.
- `user.restrict` — time out or suspend a user server-wide, and lift it.
- `message.report` — report a message.
- `message.review-reports` — see the report queue and act on reports.

## Related

- **ADRs:** ADR-007, ADR-052, ADR-105
- **FDRs:** FDR-001, FDR-004, FDR-007, FDR-016, FDR-018, FDR-019, FDR-024, FDR-046, FDR-056

## Open Questions

- Activity rate limits ([#2932](https://github.com/chattocorp/chatto/issues/2932)), thread locking and deletion ([#128](https://github.com/chattocorp/chatto/issues/128), [#125](https://github.com/chattocorp/chatto/issues/125)), and emergency lockdown ([#258](https://github.com/chattocorp/chatto/issues/258)) are in the epic but not in this record.
- Should a reviewer see earlier reports and restrictions of the same user in one place?
