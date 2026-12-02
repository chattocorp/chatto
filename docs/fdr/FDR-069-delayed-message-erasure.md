# FDR-069: Delayed Message Erasure

**Status:** Proposed
**Last reviewed:** 2026-12-02

## Overview

An operator can configure a delay between a message deletion and the erasure of its body on the server. The message disappears for all members at once, as today. Only the erasure waits. During the delay, moderators can still secure the content as evidence, so that an author cannot remove abuse by deleting it quickly. It is part of the moderation epic [#2275](https://github.com/chattocorp/chatto/issues/2275) and covers [#2277](https://github.com/chattocorp/chatto/issues/2277). Nothing in this record is implemented. When the decisions are made, this record changes to **Planned** and describes only the selected design. When it ships, its behavior moves into FDR-004.

## Current Behavior

- **Message deletion (FDR-004, decisions 6 and 7; ADR-007).** Deletion appends a retraction at once. A placeholder without context disappears from clients at once. A durable job then erases the body payload from the event log. Attachments are deleted when they belong to that exact message.
- **Edits (FDR-004, decision 6).** An edit also starts the erasure of the obsolete body payload.
- **Background jobs (ADR-123, FDR-056).** The JOBS queue has no scheduling. FDR-056 lists the scheduling of deletion grace periods as an open question.

## Proposed Behavior

- The operator sets **Message erasure delay** in server configuration: 0 to 30 days. The default is 0, which is the current behavior.
- A deletion behaves for members exactly as today: the message disappears at once, and clients remove it at once. Search removes it at once.
- The erasure of the body, the attachment descriptions, and the attachment bytes runs at the end of the delay instead of at once. Obsolete bodies of edits wait for the same delay.
- During the delay, the deleted content is readable only through the moderation evidence path (decision 3). No member, no normal read, and no search can see it.
- The deletion dialog states the delay: "This message is removed for everyone now. The server erases it after N days."
- When the author's account is deleted, the account's keys are destroyed after the crypto-shredding delay (FDR-066), which also ends the readability of retained bodies.

## Open Decisions

### 1. Build it, and when

**Recommendation:** Yes, in 0.7.0 together with message reports (FDR-068). Without it, an author can delete abuse before anyone reports it.

### 2. How a reviewer reaches deleted content

Clients remove a deleted message at once, so no member can report it from the timeline.

- **A: report entries include recent deletions of the author in the same conversation.** When a member reports a message or reports a user from the user card in a room or DM, the entry also shows the messages of that user that were deleted in the same room or DM within the delay, and earlier versions of edited messages. The reporter is a member of that conversation, so the reviewer sees only content that the reporter could have seen.
- **B: reviewers list the recent deletions of any user.** This gives access without consent and breaks the boundary of FDR-021.
- **C: clients keep a local record of deleted messages for reporting.** This contradicts the rule that clients remove deleted content at once.

**Recommendation:** Option A. Add **Report user** to the user card in a room or DM. It creates a report entry about that user in that conversation (FDR-068).

### 3. Evidence capture

When a report entry is created, the server copies the matching deleted content into the evidence of the entry, with the entry's own key (FDR-068). After that, the erasure at the end of the delay does not affect the evidence.

**Recommendation:** Copy at report time, not at review time, so that the evidence does not depend on how fast a reviewer reacts.

### 4. Privacy

- During the delay, the encrypted body stays in the event log, and each backup contains it. This is the cost of the feature, and the deletion dialog states it.
- Members cannot read deleted content during the delay. The only reader is the evidence capture for a report.
- The maximum of 30 days keeps erasure without undue delay.

**Recommendation:** Accept these costs with the default of 0, so that each operator decides.

### 5. Scheduling

**Recommendation:** Use the "not before" time in `pkg/jobs` that account suspension (FDR-065, decision 3) proposes. The erasure job is idempotent, so a repeated or late job has no effect.

## Gates

- `server.manage` (exists) — set the message erasure delay.
- `message.report` (proposed, FDR-068) — also gates **Report user**.

## Related

- **ADRs:** ADR-007, ADR-123
- **FDRs:** FDR-004, FDR-021, FDR-033, FDR-056, FDR-065, FDR-066, FDR-068
