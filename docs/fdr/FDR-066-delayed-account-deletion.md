# FDR-066: Delayed Account Deletion

**Status:** Proposed
**Last reviewed:** 2026-12-02

## Overview

An operator can configure a delay between an account deletion and its crypto-shredding. During the delay, an administrator can undo the deletion. It is a server safety tool of the moderation epic [#2275](https://github.com/chattocorp/chatto/issues/2275) and covers [#2276](https://github.com/chattocorp/chatto/issues/2276). Nothing in this record is implemented. When the decisions are made, this record changes to **Planned** and describes only the selected design. When it ships, its behavior moves into FDR-018.

## Current Behavior

- **Account deletion (FDR-018, decision 4; ADR-007).** A durable shredding request makes all projections fail closed at once: profile, authentication, search, and authored messages. A durable job then destroys the user's keys at once. The request cannot be reversed, so a deletion is final at once.
- **Account deactivation (FDR-018).** A deactivated account keeps its data. Its messages stay visible. Reactivation restores access.
- **Background jobs (ADR-123, FDR-056).** The JOBS queue has no scheduling and no cancellation.

## Proposed Behavior

- The operator sets **Deletion delay** in server configuration: 0 to 30 days. The default is 0, which is the current behavior.
- With a delay, an account deletion deactivates the account at once and schedules the deletion for the end of the delay. The existing deletion protocol (ADR-007) runs unchanged at that time.
- During the delay, the account is a deactivated account. Its messages stay visible, and its login and email addresses stay claimed.
- A holder of `user.delete-any` can cancel the deletion, which reactivates the account, or run it at once with **Delete now**.
- The deletion dialog states the delay: "Your account will be deleted on …. Until then, an administrator can restore it."

## Open Decisions

### 1. Build it, and when

**Recommendation:** Yes, after 0.7.0. It changes what account deletion means for members, and it needs JOBS scheduling.

### 2. What happens during the delay

A delay helps after a mistake, after a deletion by someone who took over the account, or while a report about the account is open.

- **A: deactivate during the delay.** Messages stay visible until the deletion runs. A cancel reactivates the account. The deletion protocol of ADR-007 does not change; it only starts later.
- **B: hide at once, shred later.** The account and its messages disappear at once, as today, but the keys stay. A cancel makes them visible again. This needs a reversible shredding request, which changes the privacy boundary of ADR-007.
- **C: delay only the key destruction.** Everything else stays as today. Nothing can read the content during the delay, so the delay gives no undo and no evidence. It only keeps keys longer.

**Recommendation:** Option A. It gives a real undo with the existing deactivation and deletion mechanics. The deletion dialog and the privacy information of the server must state the delay, because messages stay visible during it. The maximum of 30 days keeps erasure without undue delay.

### 3. Scope

- The delay applies to self-deletion and to deletion by an administrator. An administrator can choose **Delete now**, for example for a spam account.
- A cancelled deletion stays cancelled. The scheduled job checks that the deletion is still pending, because JOBS version 1 cannot cancel a job.
- A bot owner's deletion deletes the owner's bots at the same time, as today.

**Recommendation:** Use these rules.

### 4. Scheduling

**Recommendation:** Use the "not before" time in `pkg/jobs` that account suspension (FDR-065, decision 3) proposes.

## Gates

- `server.manage` (exists) — set the deletion delay.
- `user.delete-any` (exists) — cancel a delayed deletion, or delete at once.

## Related

- **ADRs:** ADR-007, ADR-123
- **FDRs:** FDR-018, FDR-038, FDR-056, FDR-065, FDR-068
