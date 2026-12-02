# FDR-062: Member Restrictions

**Status:** Proposed
**Last reviewed:** 2026-12-02

## Overview

Member restrictions let moderators limit what a user can do without removing the account: a **mute** in a room or room group, a server-wide **timeout**, and a server-wide **suspension**. They are part of the moderation epic [#2275](https://github.com/chattocorp/chatto/issues/2275) and cover [#460](https://github.com/chattocorp/chatto/issues/460) and [#998](https://github.com/chattocorp/chatto/issues/998). Nothing in this record is implemented. It records the open decisions, with options and one recommendation for each. When the decisions are made, this record changes to **Planned** and describes only the selected design.

Message reports are in [FDR-063](FDR-063-message-reports.md). Evidence, retention, and deletion timing are in [FDR-064](FDR-064-moderation-evidence-and-retention.md).

## Current Behavior

These facts are the base for the decisions. Each comes from a record and the code.

- **RBAC (ADR-052, FDR-001).** The direct user and each named role give their nearest decision: room, then group, then server. Deny wins across these subjects. Each subject is evaluated independently, so a nearer direct-user allow replaces a server-level direct-user deny for that room. ADR-052 names this risk for suspensions that use direct-user denies. A broad deny does not restrict a separate narrow allow, for example `message.post` and `message.post-in-thread` (FDR-001, decision 10).
- **Owner override (ADR-105, FDR-046).** An owner who selects `owner` in privileged mode is allowed every permission. `admin` and `moderator` are protected roles, so their grants apply only in privileged mode.
- **Account deactivation (FDR-018).** A fixed account-state check runs at the start of each human permission resolution and denies every permission. Thus each path that resolves permissions honors it, including bot owner ceilings and call reconciliation. It also blocks sign-in and closes sessions. Owners and the administrator themselves cannot be deactivated.
- **Room suspension (FDR-019, decisions 7 and 9).** Separate moderation state, not an RBAC decision. It blocks only rejoining one channel room. The system compares its optional end time with the current time at each check, so expiry needs no background work and stays correct after a restart. Each path that must honor a room suspension calls its own check: join, add member, room invitations, the Universal-room membership rule, and notification decisions. The Moderation page lists active room suspensions and requires server-wide `room.remove-member`.
- **Calls (FDR-016).** The client stops revoked media when it receives updated room permissions. The server checks connected participants every 30 seconds and updates media grants or disconnects them.
- **DMs (FDR-007).** Only participants can read a DM. Revoking `message.post` stops new DMs and new DM messages.
- **Background jobs (ADR-123, FDR-056).** The JOBS queue retries with backoff and supports a deadline. Version 1 has no scheduling: a job cannot wait until a set time before its first attempt.

## Proposed Behavior

This section shows the behavior with all recommendations applied.

### Actions

| Action                         | Scope                      | End time                  | Blocks                                                                                                                                          | Keeps                                                              |
| ------------------------------ | -------------------------- | ------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------ |
| Mute                           | One room or one room group | Optional                  | Root messages, thread replies, attachments, echoes, reactions, pins, room invitations, call start, and call media (voice, camera, screen share) | Read access, membership, listen-only call join, all DMs            |
| Timeout                        | Server                     | Required, maximum 28 days | The mute actions in all rooms and DMs, new DMs, room creation, and joining rooms                                                                | Read access, sign-in, existing memberships                         |
| Suspension                     | Server                     | Optional                  | All reading and all actions in rooms and DMs, room lists, member lists, notifications, and calls                                                | Sign-in, the suspension screen, account settings, account deletion |
| Deactivation (exists, FDR-018) | Account                    | None                      | Sign-in and all use                                                                                                                             | Data and roles                                                     |

- A user can have one active restriction for each scope: one per room, one per room group, and one server-wide. A new restriction at the same scope replaces the old one. The strongest active restriction applies. A suspension includes everything that a timeout blocks.
- A group mute follows the current group of each room. When a room moves into the group, the mute applies there. When it moves out, the mute stops applying there.
- Restrictions do not change room membership, roles, or RBAC decisions. Room removal and room suspension (FDR-019) stay separate actions.

### Moderator experience

- Moderators apply restrictions from the user context menu and the message context menu in a room, and from the member page in server administration. The dialog asks for the action, the scope, the end time (or "until lifted"), a required internal reason, and, for a timeout or suspension, an optional note for the user.
- The Moderation page lists all active restrictions together with room suspensions: target, action, scope, moderator, reason, start time, and end time. A moderator can lift a restriction with a reason, or change its end time.
- Each apply, change, and lift is a durable fact with the moderator, the target, the scope, and the times. The audit log (FDR-021) shows these facts. The reason and the notes are encrypted (see decision 6).

### Restricted user experience

- **Mute and timeout.** The composer is disabled and shows the scope and the end time, for example "You are muted in this room until 14:00". Reaction and call controls show that they are unavailable. Other members see no indication.
- **Suspension.** After sign-in, the user sees a suspension screen instead of the server: the note for the user, the end time or "until lifted", and links to account settings and sign-out. The server is still in the server gutter. A client that does not know restrictions shows empty or access-denied screens, because the server rejects the reads.
- When a restriction starts, changes, or ends, connected clients of the user update without a reload, as for other permission changes (FDR-001).
- The client shows the end time from the restriction. It does not need a server event at the end time to show a correct countdown, but it needs one to enable the controls again (see decision 5).

### Bots

- A restriction on a human also applies to the bots that this human owns, at the same scope, because a bot's authority is bounded by its owner (FDR-038).
- A moderator can restrict a bot directly, like a human. A suspended bot can still authenticate, but it cannot read or act, so its API calls fail with a permission error.

## Open Decisions

### 1. Model: generated RBAC decisions or separate moderation state

This is the most important decision. All other decisions in this record and in FDR-063 depend on it.

**Option A: generated RBAC decisions.** A mute writes a fixed bundle of direct-user denies at room or group scope. A timeout or suspension writes a bundle at server scope, or assigns a restriction role such as `suspended`. Lift or expiry removes the generated decisions.

- For: no new authorization concept. The permission explainer (FDR-024) and every authorization path show the result without change.
- Against:
  - A nearer direct-user allow replaces a broader direct-user deny for the same subject. A server-wide suspension written as direct-user denies does not apply in a room where an operator gave the user a direct allow. A restriction role avoids this, but a nearer allow on that role has the same effect.
  - The bundle must list each narrow permission, because a broad deny does not restrict a narrow allow. Each new permission must be checked against each bundle.
  - Generated denies mix with denies that an operator wrote by hand. A lift cannot know which deny to remove, unless each stored decision gets an origin marker.
  - Expiry must remove stored facts. Until a background job runs, the restriction stays in force after its end time.
  - The permission editor shows machine-generated rows that an operator can edit by accident.
  - A restriction role brings back role denies as a moderation tool, which Chatto has avoided so far.

**Option B: separate moderation state.** A restriction is its own durable fact with a target, a scope, an action, an optional end time, a moderator, and a reason. A fixed check compares the end time with the current time, as room suspensions do. RBAC decisions do not change.

- For:
  - RBAC contains only what operators configure. No RBAC decision can bypass a restriction.
  - Expiry is correct after a restart and on every replica without a job.
  - A lift removes exactly one fact. The Moderation page shows restrictions and room suspensions together.
- Against: a second source of denies. The permission explainer must show an active restriction as a fixed reason, as it does for deactivation. Each place that checks permissions must honor it (see decision 2).

**Recommendation:** Option B. It keeps RBAC free of generated decisions and restriction roles, and it extends the room-suspension model that already works. Do not add a `suspended` role.

### 2. Where the check runs (only for option B)

**B1: at each call site.** Each command and read that a restriction affects calls a restriction check, as room suspensions do today.

- For: the restriction stays visibly outside RBAC.
- Against: room suspensions already need five separate checks. Mutes affect posting, threads, reactions, pins, echoes, invitations, and calls. Suspensions affect every read, the realtime visibility, notifications, and call reconciliation. Each missed path is a moderation bypass. Each new feature must remember the check.

**B2: one fixed pre-check at the start of permission resolution.** The resolver asks the restriction state before it reads any RBAC decision, as it does for deactivation. The restriction maps each action to a fixed list of permissions that it denies. RBAC decisions are not read or changed.

- For: every path that resolves a permission honors the restriction automatically, including bot owner ceilings, call reconciliation, notification decisions, and realtime visibility. The explainer gets the reason from the same place. New permissions need one entry in the fixed list.
- Against: the resolver knows about moderation state, as it knows about deactivation.

**Recommendation:** B2. It is the same pattern as deactivation, and it closes the bypass risk of B1. The fixed permission list for each action lives next to the permission catalog, and a test fails when a new permission is not classified.

### 3. Who can restrict whom

- Owners cannot be restricted, as for deactivation. Effective owners can still restrict others.
- A moderator cannot restrict themselves.
- A moderator can restrict a user who holds a protected role. RBAC has no rank (FDR-001, decision 6), so a restriction does not compare roles.
- The owner override in privileged mode ignores restrictions, because owners cannot be restricted. Other protected-role grants do not override a restriction.

**Recommendation:** Use these rules. They copy the rules of deactivation and need no rank.

### 4. Permissions

- **A: reuse existing permissions.** Mutes use `room.remove-member`. Timeouts and suspensions use `user.manage-accounts`.
- **B: new permissions.** `room.mute-member` (room and group scope) gates mutes. `user.restrict` (server scope) gates timeouts and suspensions, and lifting them.

**Recommendation:** Option B. A mute is a lighter action than a removal, and a timeout is a lighter action than an account change. Fresh servers grant `room.mute-member` to `moderator` at server scope and `user.restrict` to `admin`. Upgraded servers get the same grants once (ADR-113). The Moderation page requires `room.remove-member`, `room.mute-member`, or `user.restrict` at server scope.

### 5. Expiry and the JOBS queue

Chatto runs as many processes and keeps its data in NATS, so no in-process timer can own an expiry.

- The comparison of the end time with the current time is the authority, on each replica, after each restart.
- At the end time, a durable "restriction ended" fact makes connected clients enable their controls again and makes the call service restore media grants. A JOBS job appends this fact. Repeating the job is safe, because a second fact for the same restriction has no effect.
- The JOBS queue has no scheduling (ADR-123). Add one optional "not before" time to job specifications. This is an additive change to the job facts in `pkg/jobs`. The deletion grace period in FDR-064 can use the same change.
- Alternative: no job. Clients compare the end time themselves and read their capabilities again. This needs no change to `pkg/jobs`, but bots and third-party clients must implement the timer, and the call service must check end times in its 30-second cycle.

**Recommendation:** Read-time comparison as the authority, and a scheduled job for the "ended" fact. Add the "not before" time to `pkg/jobs`.

### 6. Reasons and notes

- The internal reason and the note for the user are personal data about the target. They are encrypted with the target's user-PII key. A deletion of the target's account thus erases them with the other data of that account (ADR-007). A deletion of the moderator's account does not erase them.
- Logs, job payloads, and audit-log summaries contain only opaque IDs, the action, the scope, and the times. They never contain the reason, the note, or a login.
- The target sees only the note for the user and the end time. Holders of `user.restrict` see the internal reason of timeouts and suspensions. Holders of `room.mute-member` at the applicable scope see the internal reason of mutes.

**Recommendation:** Use these rules.

### 7. Room suspensions

Room suspensions (FDR-019) already exist as separate state with an end time. With option B, they could become a fourth restriction action ("suspended from room") in the same state.

**Recommendation:** Keep room suspensions as they are for 0.7.0. Show them on the same Moderation page. Decide a merge after restrictions have shipped.

## Gates

All gates below are proposals.

- `room.mute-member` — mute a member in a room or room group, and lift it. Room and group scope.
- `user.restrict` — time out or suspend a user server-wide, and lift it. Server scope.

## Related

- **ADRs:** ADR-007, ADR-052, ADR-105, ADR-113, ADR-123
- **FDRs:** FDR-001, FDR-007, FDR-016, FDR-018, FDR-019, FDR-021, FDR-024, FDR-038, FDR-046, FDR-056, FDR-063, FDR-064

## Open Questions

- Should a restricted user be able to send a message to the moderators, for example an appeal? Not in 0.7.0.
- Should a moderator see earlier restrictions of the same user on the member page?
