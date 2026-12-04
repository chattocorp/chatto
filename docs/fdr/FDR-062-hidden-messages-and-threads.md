# FDR-062: Hidden Messages and Threads

**Status:** Proposed
**Last reviewed:** 2026-12-03

## Overview

A member can hide a message or a thread that they do not want to see. Hidden content disappears from the member's view and does not notify the member. Other members see no change. It is a personal safety tool of the moderation epic [#2275](https://github.com/chattocorp/chatto/issues/2275).

This record also describes the **personal filter**: the shared design that hiding and user muting (FDR-063) use. User blocking (FDR-064) can use it later. Nothing in this record is implemented.

## Current Behavior

- **Thread unfollow (FDR-002, FDR-044).** Unfollow removes the thread from the Threads list and stops Followed thread activity notifications and the thread's Unread dot. Direct mentions, role mentions, @here, @all, replies to the member's own message, and reactions on the member's messages in that thread still notify. A reply by the member follows the thread again.
- No other per-member way exists to remove a message from view.

## Behavior

- Each message of another user has **Hide** in its context menu. A thread root has **Hide thread**.
- A hidden message disappears completely from the member's view. No placeholder row and no **Show**.
- A hidden thread disappears with its root and all replies. It leaves the Threads list, and the server unfollows it for the member.
- Hidden content is silent. The server creates no notification occurrence and sends no push for a hidden message, for a reply or reaction in a hidden thread, or for a mention in hidden content.
- Settings has a list of hidden messages and threads with **Unhide**. This is the only undo. Unhide does not follow the thread again.
- Hidden items stay hidden on all sessions of the member. A change shows in the member's other sessions at once.
- At the limit (see the recommendation below), **Hide** fails with an error that tells the member to remove items in Settings. Chatto never removes old entries automatically.
- Hiding is not a report and not a deletion.

### Known quirks

- **Unread dot.** The room Unread dot comes from stored read boundaries (FDR-012), not from notification occurrences. A hidden new message can keep the room dot on until the member opens the room. When the member opens the room, the client marks the room read through the newest message, also when that message is hidden. No extra state is tracked.
- **Earlier notifications.** A notification that the server created before the hide stays. The member can delete it.
- **Deleted targets.** An entry stays when its message is deleted. Settings shows it as a deleted message, and it counts toward the limit until the member removes it.

## Shared Design: The Personal Filter

### Events

Each action is one EVT fact on the member's configuration subject, like notification policy changes (`UserNotificationPolicyChangedEvent`). The actions are: hide a target, unhide a target, mute a user, unmute a user. No event holds the complete set.

Each event encrypts its target with the member's user-PII key (ADR-007, `EncryptedUserString`). The plaintext target is the target kind and its IDs: the room and message, the room and thread root, or the user. Only the member ID stays in plaintext.

The limit check runs inside the existing optimistic concurrency retry on the member's configuration subject. Thus, two replicas cannot both add the last entry.

### Projection

The personal-filter projection derives, for each member, the current hidden and muted targets. Every replica keeps it in memory.

- It keeps a keyed lookup digest of each target for checks, and the encrypted target for reads. It keeps no plaintext target. This follows the user-PII rule of ADR-007 for login lookups.
- It decrypts each target once while it applies the event. A missing key after crypto-shredding is not an error: the projection skips the entry. When it applies the member's key-shredding request, it removes all entries of that member.
- It has no snapshot. A snapshot would store the digests, which ADR-007 forbids for user-PII lookups. Cold replay reads only the personal-filter events.
- The limit keeps memory bounded. See the recommendation below.

### Notification check

`NotificationOccurrenceModel.CreateMany` is the only writer of notification occurrences for messages, reactions, calls, and invitations. Push delivery reads only the facts that it writes. One check there removes each input whose recipient filters it:

- the source message is hidden, or
- the thread root of the source is hidden, or
- the actor is muted (FDR-063).

The check takes the recipient, the actor, and the message reference that the input already holds. It does not change notification policy, decisions, or storage. A notification rebuild can call the same check.

Logs, metrics, and job payloads never contain a target, a target ID, or a count for a member.

### Client filter

The view filter runs in `@chatto/client` (ADR-111). Bots and other frontends that use the client honor it. The client keeps the member's targets in a server store, removes hidden content from timelines, threads, and the Threads list, and updates the store from realtime events. The frontend keeps only the menu items and the Settings page. The server does not filter reads or realtime content.

### Public API

- A new service lists the member's targets, adds a target, and removes a target. The list returns all targets in one response, because the limit bounds it. Each target is a oneof: message, thread, or user.
- A content-free realtime event, like `ViewerPreferencesChangedEvent`, goes only to the member. The client then reads the list again.
- A new client on an older server gets `Unimplemented`. It hides **Hide**, **Mute**, and the Settings page. The minimum connectable server version does not change.

### Audit log

The audit log (FDR-021) shows the subject, the event type, the actor, the time, and the event as JSON. Encrypted fields show only as ciphertext. Thus, an administrator can see that a member changed their personal filter at a given time, and can count the changes. The administrator cannot see the target. No change to the audit log is necessary. With one event family (see below), the administrator also cannot see whether the member hid content or muted a user.

### Recommendations for review

- **Limits:** 1,000 hidden messages and threads, and 1,000 muted users, for each member. One entry uses about 200 bytes of memory on each replica (estimate). The maximum is about 400 KB for each member. Most members have few or no entries.
- **Event families:** One family of two events, "target added" and "target removed". The action (hide or mute) is inside the encrypted target. The audit log then does not show which action the member took. Blocking adds a level inside the ciphertext and needs no new event type. The alternative is a hide family and a mute family. It is equally simple, but the event type shows the action.
- **No ADR.** The design reuses existing patterns: configuration facts, user-PII encryption, and the client filter of ADR-111.

## Gates

None. Every member can hide content. No permission gates it, so an operator cannot take it away.

## Open Decisions

### 1. Unread dot for filtered content

- **A:** Accept the Unread dot quirk above.
- **B:** The Unread dot computation also reads the personal filter.

**Recommendation:** Option A. Option B adds the check to a hot read path, and the dot clears when the member opens the room.

## Related

- **ADRs:** ADR-007, ADR-045, ADR-111
- **FDRs:** FDR-002, FDR-012, FDR-021, FDR-044, FDR-063, FDR-064, FDR-068

## Open Questions

- Should **Hide** also offer **Report** (FDR-068) as one step?
