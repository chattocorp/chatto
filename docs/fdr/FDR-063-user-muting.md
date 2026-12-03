# FDR-063: User Muting

**Status:** Proposed
**Last reviewed:** 2026-12-03

## Overview

A member can mute another user. Activity of the muted user then does not notify the member. The muted user does not notice. It is a personal safety tool of the moderation epic [#2275](https://github.com/chattocorp/chatto/issues/2275). Muting uses the personal filter of FDR-062: the same events, projection, notification check, API, and privacy rules. Nothing in this record is implemented.

## Current Behavior

- **Notification delivery (FDR-012).** Each signal class resolves to Off, Unread dot, In-app, or Push from a room override, a group override, and the server preference. No setting applies to an author.
- **Deactivated accounts (FDR-018).** Pickers for new DMs, mentions, and invitations omit deactivated accounts. This is the only existing filter by author.

## Behavior

- The user card and the user context menu have **Mute**. Settings lists muted users with **Unmute**.
- Activity of the muted user creates no notification occurrence and no push for the member: no mentions, replies, reactions, DMs, calls, or invitations. The notification check of FDR-062 does this on the server.
- DMs from the muted user still arrive. They do not notify.
- A member cannot mute themselves. A member can mute anyone else, also bots, moderators, and owners. A muted moderator can still moderate the member.
- The mute shows in the member's other sessions at once.
- At the limit (FDR-062), **Mute** fails with an error that tells the member to remove users in Settings.
- The muted user sees no change. Nothing counts how many members muted a user.

### Known quirks

- **Unread dot.** A new root message of the muted user can light the room Unread dot, as for hidden messages (FDR-062). It clears when the member opens the room.
- **Earlier notifications.** Notifications created before the mute stay.

## Open Decisions

### 1. What the member sees of a muted user's messages

- **A: fold.** Each message becomes a one-line row "Message from a muted user" with **Show**. Reactions and typing indicators of the muted user do not show. The client filter of FDR-062 does this.
- **B: remove.** The messages disappear completely, as hidden messages do. Threads read strangely, because replies answer messages that the member cannot see. DMs from the muted user arrive but cannot be read, so the member must unmute to read them.
- **C: notifications only.** The messages, reactions, and typing indicators stay visible as normal. Only notifications stop.

**Recommendation:** Option C. Muting is the soft tool: "stop alerting me". It keeps threads and DMs readable and needs no client filter for users. A member who wants a message out of view can hide it (FDR-062). A member who wants a user out of view gets blocking (FDR-064), which the server enforces. Option A is the second choice if muting must also reduce what the member sees.

## Gates

None. Every member can mute. No permission gates it, so an operator cannot take it away.

## Related

- **ADRs:** ADR-007, ADR-111
- **FDRs:** FDR-005, FDR-007, FDR-010, FDR-012, FDR-018, FDR-062, FDR-064

## Open Questions

- Should a mute have an optional end time, for example "mute for 24 hours"?
