# FDR-064: User Blocking

**Status:** Proposed
**Last reviewed:** 2026-12-03

## Overview

A member can block another user. The member then never sees that user again, and the blocked user does not notice. The server enforces the block: it does not deliver the blocked user's content and interactions to the member. It is a personal safety tool of the moderation epic [#2275](https://github.com/chattocorp/chatto/issues/2275). Nothing in this record is implemented. When the decisions are made, this record changes to **Planned** and describes only the selected design.

## Current Behavior

- No per-member filter by author exists. The personal filter of FDR-062, which user muting (FDR-063) uses, proposes the first one.
- **Realtime visibility (ADR-105).** The realtime hub already keeps visibility state for each user and decides for each event and session what to deliver.
- **Calls (FDR-016)** are shared voice and video sessions in a room. A client cannot hide one participant's audio from the shared call without leaving it.

## Proposed Behavior

- The user card and the user context menu have **Block**. Settings lists blocked users with **Unblock**.
- For the member, the blocked user's messages, reactions, typing indicators, and presence do not show at all. Their replies in threads do not show.
- A thread that the blocked user started shows as "Message from a blocked user", so that the replies of others keep their context.
- DMs with the blocked user leave the member's room list. New DMs from the blocked user do not show and do not notify.
- Pickers for new DMs, mentions, and invitations omit the blocked user for the member.
- Activity of the blocked user creates no notification for the member.
- The server enforces all of this. Reads, realtime events, search results, member lists, notifications, and push for the member never contain the blocked user's content or activity. A client cannot show what the server does not send.
- The blocked user sees no change. They can still read the member's messages in shared rooms, mention the member, and send DMs. The server accepts these interactions as usual but does not deliver them to the member. Nothing tells the blocked user about the block.
- A call shows "A blocked user is in this call" to the member, and the member decides whether to join.

## Open Decisions

### 1. Build it, and when

**Recommendation:** Yes, after 0.7.0. The server must filter every read and every realtime path for the member: timelines, threads, search, members, presence, typing, DMs, notifications, and push. Build it on the personal filter of FDR-062 when muting has shipped.

### 2. One list with muting

- **A: one per-user list with a level for each user:** Muted or Blocked.
- **B: two independent lists.**

**Recommendation:** Option A. Block is a stronger mute. The member sees one control with two levels and one settings list. Events, storage, and privacy follow the personal filter of FDR-062.

### 3. Where the block is checked

- **A: in the client.** The server sends all content, and `@chatto/client` removes it. A client that does not use `@chatto/client`, or an old client, shows the blocked user's content.
- **B: on the server.** Each read API and each realtime delivery to the member removes the blocked user's content. Notification decisions skip activity of the blocked user. Interactions of the blocked user that target the member, such as a DM, a mention, or a reaction on the member's message, are stored as usual but not delivered to the member.

**Recommendation:** Option B. A block is a safety promise, and it must hold for every client. The realtime hub already decides delivery for each user (ADR-105), so the block set fits there. Shared projections stay shared: the filter runs on the result for the member, not inside the projection. User muting (FDR-063) changes the member's view less or not at all, so it needs no server filter.

The server needs the block set of each member in memory. The events encrypt their targets with the member's user-PII key (FDR-062). The personal-filter projection decrypts each target when it applies the event and keeps only a keyed lookup digest in memory, as the user projection does for login lookups (ADR-007).

### 4. Silent DMs

The request is that the blocked user does not notice the block. Therefore the server accepts and stores their DMs to the member, but does not deliver them to the member while the block lasts. After an unblock, the member sees them.

- **A: silent, as above.**
- **B: reject new DMs with a visible error.** Stronger protection, but the blocked user learns about the block.

**Recommendation:** Option A, as requested.

### 5. Limits

- A member cannot block themselves.
- A member can block anyone, also bots, moderators, and owners. A blocked moderator can still moderate the member. Moderation notices, such as a room notice (FDR-054), still show.

**Recommendation:** Use these limits.

## Gates

None. Every member can block. No permission gates the action, so an operator cannot take it away. The server enforces each block.

## Related

- **ADRs:** ADR-007, ADR-105
- **FDRs:** FDR-007, FDR-010, FDR-011, FDR-012, FDR-016, FDR-033, FDR-054, FDR-062, FDR-063, FDR-068
