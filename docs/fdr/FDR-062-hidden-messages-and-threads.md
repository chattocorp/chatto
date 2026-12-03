# FDR-062: Hidden Messages and Threads

**Status:** Proposed
**Last reviewed:** 2026-12-03

## Overview

A member can hide a message or a thread that they no longer want to see. Hiding affects only that member. It is a personal safety tool of the moderation epic [#2275](https://github.com/chattocorp/chatto/issues/2275). Nothing in this record is implemented. When the decisions are made, this record changes to **Planned** and describes only the selected design.

## Current Behavior

- **Thread follow (FDR-002, FDR-044).** A member can unfollow a thread. The thread then leaves the Threads list, and followed-thread notifications stop. A later reply by the member follows the thread again. A mention follows a thread only when the member has no follow state, so an unfollow stays.
- No other per-member way exists to remove a message from view. The member can only ask a moderator or leave the room.

## Proposed Behavior

- Each message has **Hide** in its context menu, also messages of the member and of other members.
- A hidden message disappears completely from the member's view. No "Hidden message" row stays. Undo is only in Settings.
- Hiding a thread root hides the thread: the root and all replies disappear, and the thread leaves the Threads list. The client also unfollows the thread, so followed-thread notifications stop.
- Settings has a list of hidden items with **Unhide**. Unhide does not follow the thread again; the member can follow it again in the thread.
- Hidden items stay hidden on all devices and in all tabs of the member, also while they are open.
- Hiding is not a report and not a deletion. Other members see no change.

## Decided

- **Remove, do not fold.** The owner decided this. Undo is only in Settings.
- **The filter runs in `@chatto/client`** (ADR-111). Bots and other frontends that use the client honor hidden items. Timelines, threads, the Threads list, search results, and notification lists omit hidden items. Hiding protects what the member sees. It is not access control.
- **Storage in the user store** (ADR-132), not in EVT events. Only the client uses the list. The audit log (FDR-021) does not need to know that one member hid another member's message.
- **A plain hard limit.** At the limit, **Hide** fails with a clear error. No entry is removed automatically.

## Open Decisions

### 1. Build it, and when

**Recommendation:** Yes, in 0.7.0, after the user store of ADR-132. The server part of hidden threads is the existing unfollow.

### 2. Entry format

- **A: one key for each hidden item:** `chatto.hidden.{messageId}`. The value has the room ID and the hide time.
- **B: one key for the complete list.**

**Recommendation:** Option A. Two devices that hide different items never conflict (ADR-132, section 2). A message ID is `E` and 14 case-sensitive characters from `[0-9A-Za-z]`; a thread is identified by its root message ID. Thus the key is 29 bytes, and a compact value with the room ID and the hide time is about 38 bytes: about 67 bytes for each entry. The client knows from the message whether it is a thread root.

### 3. Limit

**Recommendation:** 1,000 hidden items. They use about 65 KiB, about half of the 128 KiB user-store quota. `@chatto/client` checks the limit before it writes and returns a typed error. The user-store quota stops a client that does not check.

### 4. Replies to a hidden message

A reply outside the hidden thread can show its attribution to the hidden message.

**Recommendation:** Show the attribution as for a message that is not available, with no text. The reply stays visible. The member hid the message, not the replies to it.

### 5. Unread state and notifications

The server does not know which items a member hid (ADR-132, section 9).

- A hidden newest root message keeps the room Unread until the member opens it.
- A mention or a reply to the member inside hidden content still creates a notification and a push.

**Recommendation:** Accept both. `@chatto/client` omits notifications for hidden targets from lists and from the counts that it derives. Add no server state.

## Gates

None. Every member can hide content. No permission gates it, so an operator cannot take it away. On a server without the user store, the client does not show **Hide**.

## Related

- **ADRs:** ADR-007, ADR-111, ADR-132
- **FDRs:** FDR-002, FDR-012, FDR-021, FDR-044, FDR-063, FDR-064, FDR-068

## Open Questions

- Should **Hide** also offer **Report** (FDR-068) as one step?
