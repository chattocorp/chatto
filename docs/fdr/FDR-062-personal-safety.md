# FDR-062: Personal Safety

**Status:** Proposed
**Last reviewed:** 2026-12-02

## Overview

Personal safety tools let each member control what they see, without a moderator: **hide** a message or a thread, **mute** another user, and **block** another user. They affect only the member who uses them. The other user does not notice. This record is part of the moderation epic [#2275](https://github.com/chattocorp/chatto/issues/2275). Nothing in it is implemented. For each feature it records the approach options, whether to build it, and a release. When the decisions are made, this record changes to **Planned** and describes only the selected design.

Moderator and operator tools are in [FDR-063: Server Safety](FDR-063-server-safety.md). Reports are in [FDR-064: Content Safety](FDR-064-content-safety.md).

## Current Behavior

- **Thread follow (FDR-044, FDR-002).** A member can unfollow a thread. The thread then leaves the Threads list, and most thread notifications stop. The thread stays visible in its room.
- **Notification delivery (FDR-012).** Each signal class resolves to Off, Unread dot, In-app, or Push from a room override, a group override, and the server preference. The settings apply to rooms, not to authors.
- **Deactivated accounts (FDR-018).** New-DM, mention, and invitation pickers omit deactivated accounts. This is the only existing filter by author.
- **No per-user filter exists.** A member cannot hide content of another member. The only answer is to ask a moderator, or to leave the room.

## Proposed Behavior

### Hide a message or a thread

- Each message has **Hide** in its context menu, also the messages of other members. A hidden message becomes a one-line row "Hidden message" with **Show**. A hidden thread root also hides its replies, removes the thread from the Threads list, and unfollows it.
- Hidden items stay hidden on all devices of the member. Settings has a list of hidden items with **Unhide**.
- Hiding is not a report and not a deletion. Other members see no change.

### Mute a user

- The user card and the user context menu have **Mute**. The muted user's messages become one-line rows "Message from a muted user" with **Show**. Their reactions do not show in reaction counts for the member. Their typing indicator does not show.
- Activity of the muted user creates no notification, no unread dot, and no push for the member: no mentions, no replies, no reactions, no DMs. DMs from the muted user still arrive, but fold and do not notify.
- The muted user sees no change, and the mute list is private to the member.

### Block a user

- **Block** is a stronger mute. The blocked user's messages, reactions, typing indicators, and presence do not show to the member at all. Their DMs with the member leave the room list. Replies that the blocked user made in a thread do not show. A thread that the blocked user started shows as "Message from a blocked user" so that the replies of others keep their context.
- Pickers for new DMs, mentions, and invitations omit the blocked user for the member.
- The blocked user sees no change. They can still read the member's messages in shared rooms, mention the member, and send DMs. The member does not see these DMs, and nothing tells the blocked user.
- A block cannot hide a voice or video call. A call shows "A blocked user is in this call" to the member, and the member decides to join.

## Open Decisions

### 1. Build these features?

| Feature                | Build? | Release     | Why                                                                                                                                          |
| ---------------------- | ------ | ----------- | -------------------------------------------------------------------------------------------------------------------------------------------- |
| Hide message or thread | Yes    | 0.7.0       | Small. Uses the existing unfollow for threads.                                                                                               |
| Mute user              | Yes    | 0.7.0       | The most-asked personal tool. Notifications must filter by author, which is contained work.                                                  |
| Block user             | Yes    | After 0.7.0 | Every view must filter (timelines, threads, search, members, presence, typing, DMs, calls). Build it on the mute list when mute has shipped. |

**Recommendation:** As in the table.

### 2. One list or separate features

- **A: one per-user list with a level for each user**: Muted or Blocked. Block adds more filters to mute.
- **B: two independent lists.**

**Recommendation:** Option A. Block is a stronger mute, and the user sees one control with two levels. The settings page shows one list.

### 3. Where the filter runs

A personal filter protects what the member sees. It is not an access control: the member could read this content anyway, and the blocked user's content is not secret to them.

- **A: in the client.** The server sends all content as today. `@chatto/client` applies the list to timelines, threads, search results, member lists, presence, and typing. The bundled frontend renders the folded rows.
- **B: on the server.** Each read and each realtime event filters for the viewer.
- **Notifications are always on the server**, because push and the notification list do not pass through a client filter.

**Recommendation:** Option A for content. Notifications filter on the server. Server filtering of each read and each realtime fan-out costs much and changes cached shared views (ADR-105 already keeps two visibility states for owners). Put the filter in `@chatto/client`, so bots and other frontends that use the client honor the list (ADR-111). A third-party client that does not use `@chatto/client` shows all content, which is acceptable for a visibility filter.

### 4. Storage and privacy of the lists

- The hidden items and the mute/block list are user configuration facts, like notification preferences (FDR-012).
- A mute or block list shows relationships between members, which is personal data. Encrypt the list entries with the member's user-PII key, so that account deletion erases them (ADR-007).
- Only the member can read their lists. Moderators and operators cannot see them, and no count of "users who blocked X" exists. Such a count would tell moderators about private choices.
- Logs and job payloads contain no list content.

**Recommendation:** Use these rules.

### 5. Limits

- A member cannot mute or block themselves.
- A member can mute or block anyone, also bots, moderators, and owners. A muted moderator can still moderate the member, for example delete their message.
- Content of a muted or blocked user in a room notice (FDR-054) or a pinned list still shows folded.
- Maximum list size: 1,000 entries for each kind. This keeps the client filter fast.

**Recommendation:** Use these limits.

## Gates

None. Every member can hide, mute, and block. No permission gates these personal tools, so an operator cannot take them away.

## Related

- **ADRs:** ADR-007, ADR-105, ADR-111
- **FDRs:** FDR-002, FDR-007, FDR-010, FDR-011, FDR-012, FDR-016, FDR-018, FDR-044, FDR-054, FDR-063, FDR-064

## Open Questions

- Should a member be able to block a user from starting new DMs with them, with a visible "cannot send" error? This would let the blocked user notice the block, which the request excludes.
- Should hiding a message also offer **Report**, as one step for the member?
