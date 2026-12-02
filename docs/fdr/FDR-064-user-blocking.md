# FDR-064: User Blocking

**Status:** Proposed
**Last reviewed:** 2026-12-02

## Overview

A member can block another user. The member then never sees that user again, and the blocked user does not notice. It is a personal safety tool of the moderation epic [#2275](https://github.com/chattocorp/chatto/issues/2275). Nothing in this record is implemented. When the decisions are made, this record changes to **Planned** and describes only the selected design.

## Current Behavior

- No per-member filter by author exists. User muting (FDR-063) proposes the first one.
- **Calls (FDR-016)** are shared voice and video sessions in a room. A client cannot hide one participant's audio from the shared call without leaving it.

## Proposed Behavior

- The user card and the user context menu have **Block**. Settings lists blocked users with **Unblock**.
- For the member, the blocked user's messages, reactions, typing indicators, and presence do not show at all. Their replies in threads do not show.
- A thread that the blocked user started shows as "Message from a blocked user", so that the replies of others keep their context.
- DMs with the blocked user leave the member's room list. New DMs from the blocked user do not show and do not notify.
- Pickers for new DMs, mentions, and invitations omit the blocked user for the member.
- Activity of the blocked user creates no notification for the member.
- The blocked user sees no change. They can still read the member's messages in shared rooms, mention the member, and send DMs. Nothing tells them about the block.
- A call shows "A blocked user is in this call" to the member, and the member decides whether to join.

## Open Decisions

### 1. Build it, and when

**Recommendation:** Yes, after 0.7.0. Every view must filter: timelines, threads, search, members, presence, typing, DMs, notifications, and calls. Build it on the mute list when user muting (FDR-063) has shipped.

### 2. One list with muting

- **A: one per-user list with a level for each user:** Muted or Blocked.
- **B: two independent lists.**

**Recommendation:** Option A. Block is a stronger mute. The member sees one control with two levels and one settings list. Storage and privacy follow FDR-063, decision 3.

### 3. Where the filter runs

**Recommendation:** As for muting: content in `@chatto/client`, notifications on the server (FDR-063, decision 2). A block protects what the member sees. It does not stop the blocked user from reading shared rooms; reports (FDR-068) and moderation do that.

### 4. Silent DMs

The request is that the blocked user does not notice the block. Therefore their DMs to the member are accepted and stored, but never shown to the member while the block lasts. After an unblock, the member sees them.

- **A: silent, as above.**
- **B: reject new DMs with a visible error.** Stronger protection, but the blocked user learns about the block.

**Recommendation:** Option A, as requested.

### 5. Limits

- A member cannot block themselves.
- A member can block anyone, also bots, moderators, and owners. A blocked moderator can still moderate the member. Moderation notices, such as a room notice (FDR-054), still show.

**Recommendation:** Use these limits.

## Gates

None. Every member can block. No permission gates it, so an operator cannot take it away.

## Related

- **ADRs:** ADR-007, ADR-111
- **FDRs:** FDR-007, FDR-010, FDR-011, FDR-012, FDR-016, FDR-033, FDR-054, FDR-062, FDR-063, FDR-068
