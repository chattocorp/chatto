# FDR-062: Hidden Messages and Threads

**Status:** Proposed
**Last reviewed:** 2026-12-02

## Overview

A member can hide a message or a thread that they no longer want to see. Hiding affects only that member. It is a personal safety tool of the moderation epic [#2275](https://github.com/chattocorp/chatto/issues/2275). Nothing in this record is implemented. When the decisions are made, this record changes to **Planned** and describes only the selected design.

## Current Behavior

- **Thread follow (FDR-002, FDR-044).** A member can unfollow a thread. The thread then leaves the Threads list, and most thread notifications stop. The thread stays visible in its room.
- No other per-member way exists to remove a message from view. The member can only ask a moderator or leave the room.

## Proposed Behavior

- Each message has **Hide** in its context menu, also messages of other members. A hidden message becomes a one-line row "Hidden message" with **Show**.
- Hiding a thread root also hides its replies, removes the thread from the Threads list, and unfollows the thread.
- Hidden items stay hidden on all devices of the member. Settings has a list of hidden items with **Unhide**.
- Hiding is not a report and not a deletion. Other members see no change.

## Open Decisions

### 1. Build it, and when

**Recommendation:** Yes, in 0.7.0. It is small, and threads reuse the existing unfollow.

### 2. Fold or remove

- **A: fold.** A one-line row with **Show** stays.
- **B: remove.** The message disappears from the member's timeline.

**Recommendation:** Option A. Replies to a hidden message keep their context, and the member can undo a hide by mistake. User blocking (FDR-064) removes content completely when a member wants that.

### 3. Where the filter runs

**Recommendation:** In `@chatto/client`, so that bots and other frontends that use the client honor hidden items (ADR-111). The server only stores the list and stops notifications for hidden threads. Hiding protects what the member sees. It is not access control.

### 4. Storage

**Recommendation:** Store hidden items as user configuration facts, like notification preferences (FDR-012). Encrypt the entries with the member's user-PII key, so that account deletion erases them (ADR-007). Only the member can read the list. Maximum 10,000 entries; the oldest entry goes when the list is full.

## Gates

None. Every member can hide content. No permission gates it, so an operator cannot take it away.

## Related

- **ADRs:** ADR-007, ADR-111
- **FDRs:** FDR-002, FDR-012, FDR-044, FDR-063, FDR-064, FDR-068

## Open Questions

- Should **Hide** also offer **Report** (FDR-068) as one step?
