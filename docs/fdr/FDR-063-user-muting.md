# FDR-063: User Muting

**Status:** Proposed
**Last reviewed:** 2026-12-02

## Overview

A member can mute another user. Activity of the muted user then causes no notifications for the member, and the muted user's messages fold. The muted user does not notice. It is a personal safety tool of the moderation epic [#2275](https://github.com/chattocorp/chatto/issues/2275). Nothing in this record is implemented. When the decisions are made, this record changes to **Planned** and describes only the selected design.

## Current Behavior

- **Notification delivery (FDR-012).** Each signal class resolves to Off, Unread dot, In-app, or Push from a room override, a group override, and the server preference. No setting applies to an author.
- **Deactivated accounts (FDR-018).** Pickers for new DMs, mentions, and invitations omit deactivated accounts. This is the only existing filter by author.

## Proposed Behavior

- The user card and the user context menu have **Mute**. Settings lists muted users with **Unmute**.
- The muted user's messages become one-line rows "Message from a muted user" with **Show**. Their reactions do not count for the member. Their typing indicator does not show.
- Activity of the muted user creates no notification, no unread dot, and no push for the member: no mentions, no replies, no reactions, no DMs.
- DMs from the muted user still arrive, but fold and do not notify.
- The muted user sees no change.

## Open Decisions

### 1. Build it, and when

**Recommendation:** Yes, in 0.7.0. It is the most-asked personal tool. Notifications must filter by author, which is contained work in the notification decisions.

### 2. Where the filter runs

A mute protects what the member sees. It is not access control: the member can read this content anyway.

- **A: in the client.** The server sends all content as today. `@chatto/client` folds messages and removes reactions and typing indicators of muted users.
- **B: on the server.** Each read and each realtime event filters for the viewer.

Notifications always filter on the server, because push and the notification list do not pass through a client filter.

**Recommendation:** Option A for content. Server filtering of each read and each realtime fan-out costs much and changes shared cached views. Putting the filter in `@chatto/client` makes bots and other frontends that use the client honor it (ADR-111). A third-party client without `@chatto/client` shows all content, which is acceptable for a visibility filter.

### 3. Storage and privacy

- The mute list is user configuration, like notification preferences (FDR-012).
- A mute list shows relationships between members, which is personal data. Encrypt the entries with the member's user-PII key, so that account deletion erases them (ADR-007).
- Only the member can read the list. No count of "users who muted X" exists, because it would tell moderators about private choices.
- Logs and job payloads contain no list content.

**Recommendation:** Use these rules. User blocking (FDR-064) uses the same list with a second level.

### 4. Limits

- A member cannot mute themselves.
- A member can mute anyone, also bots, moderators, and owners. A muted moderator can still moderate the member.
- Maximum 1,000 entries, so that the client filter stays fast.

**Recommendation:** Use these limits.

## Gates

None. Every member can mute. No permission gates it, so an operator cannot take it away.

## Related

- **ADRs:** ADR-007, ADR-111
- **FDRs:** FDR-005, FDR-007, FDR-010, FDR-012, FDR-018, FDR-062, FDR-064

## Open Questions

- Should a mute have an optional end time, for example "mute for 24 hours"?
