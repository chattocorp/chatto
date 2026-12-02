# FDR-064: Moderation Evidence and Retention

**Status:** Proposed
**Last reviewed:** 2026-12-02

## Overview

Moderators need to see reported content after its author deletes it. Members need deletion to mean deletion. This record balances the two: what a report keeps as evidence, for how long, and whether message deletion and account deletion get a delay. It is part of the moderation epic [#2275](https://github.com/chattocorp/chatto/issues/2275) and covers [#2277](https://github.com/chattocorp/chatto/issues/2277) and [#2276](https://github.com/chattocorp/chatto/issues/2276). Nothing in this record is implemented. It records the open decisions, with options and one recommendation for each. When the decisions are made, this record changes to **Planned** and describes only the selected design.

The report workflow is in [FDR-063](FDR-063-message-reports.md). Restrictions are in [FDR-062](FDR-062-member-restrictions.md).

## Current Behavior

- **Message deletion (FDR-004, decisions 6 and 7; ADR-007).** Deletion appends a retraction at once and starts a durable job that erases the body payload from the event log. Attachments and their derivatives are deleted when the asset belongs to that exact message. A placeholder without context disappears at once. No one can restore or read a deleted message. A backup taken before the erasure still contains the encrypted body.
- **Account deletion (FDR-018, decision 4; ADR-007).** A durable shredding request makes all projections fail closed at once: profile, authentication, search, and authored messages. A durable job then destroys the user's keys at once. Key encryption keys are not in backups, so a restore does not make the content readable again.
- **Per-user encryption (ADR-007).** Message bodies, attachment descriptions, and user PII are encrypted with per-user, purpose-scoped keys. Wrapped data keys are in the runtime state and in backups. The key encryption keys are in a separate key store that backups exclude.
- **Background jobs (ADR-123, FDR-056).** The JOBS queue has no scheduling. FDR-056 lists the scheduling of deletion grace periods as an open question.
- **No content for operators (FDR-021, decisions 2 and 3).** Server administration never shows message content.

## Proposed Behavior

This section shows the behavior with all recommendations applied.

- When a member reports a message (FDR-063), the server keeps a copy of the message as evidence: the body, the attachment descriptions, and the attachments with their derivatives. The first report of a message makes the copy. Later reports of the same message use it.
- The evidence is encrypted with a key that belongs to the report entry, not to the author. The key works like a per-user key (ADR-007): the wrapped data key is in the runtime state, and the key encryption key is in the key store that backups exclude.
- When the author deletes the message, or a reviewer deletes it, the message disappears for everyone as today. The evidence stays until the report entry closes and its retention ends.
- When the author deletes their account, the evidence of an open or recently closed report stays. The evidence shows the author as a deleted user.
- When the reporter deletes their account, the reporter's note is erased with the reporter's keys. The report stays with the category only.
- 90 days after the report entry closes, a durable job destroys the evidence key and deletes the evidence attachments. A reviewer can destroy the evidence at once with **Delete evidence**, for example for content that must not be kept.
- Evidence is not in the search index, the realtime stream, notifications, or logs. Logs and job payloads contain only opaque IDs.
- Message deletion and account deletion keep their current timing: no grace period and no shredding delay.

## Open Decisions

### 1. What a report keeps

- **A: a reference only.** The report points to the message. When the author deletes the message, the evidence is gone.
- **B: a copy of the text only.** The body and the attachment descriptions, but not the attachments.
- **C: a copy of the text and the attachments.** The evidence takes its own reference to the attachments, so the deletion of the message does not delete their bytes while the evidence exists.

**Recommendation:** Option C. A reference is useless against an author who deletes quickly, which is the reason for #2277. Abuse is often an image, so text only is not enough. The **Delete evidence** action and the fixed retention limit the time that the server keeps the content.

### 2. Evidence encryption and the author's account deletion

- **A: a key for each report entry.** The evidence survives the author's account deletion until its retention ends. An abuser cannot erase the evidence by deleting the account.
- **B: the author's key.** The evidence is encrypted with the author's message key, like the message. The author's account deletion erases it, together with all other content of the author.

**Recommendation:** Option A. Evidence that the author can erase does not protect the community. This is a deliberate exception to "account deletion makes all of my content unreadable". The account-deletion dialog, the privacy information of the server, and the release notes must say that reported content is kept for a limited time after a report.

### 3. Evidence retention

- **A: fixed.** 90 days after the report entry closes.
- **B: configurable by the operator,** with 90 days as the default and a maximum such as 365 days.
- **C: until a reviewer deletes it.** No automatic limit.

**Recommendation:** Option A for 0.7.0. A fixed limit is simple to explain in the privacy text. Make it configurable only when operators ask. Option C keeps content without a limit.

The retention job must wait 90 days before its first attempt. This needs the "not before" time in the JOBS queue that FDR-062 (decision 5) proposes.

### 4. Grace period for message deletion (#2277)

#2277 proposes to keep the body of a deleted message for a configurable time, so that moderators can still inspect it. The retraction would still hide the message at once.

This conflicts with FDR-004 (decision 6) and ADR-007: deletion would no longer erase the body at once. During the period, each backup contains the body, and a member who deletes a message by mistake or for their safety has no immediate erasure. A grace period also gives little value. A placeholder without context disappears at once (FDR-004, decision 7), so no member can report a message after its deletion. Only content that someone reported before the deletion is useful to a moderator, and the evidence copy (decision 1) already keeps it.

- **A: no grace period.** Keep the current behavior. The evidence copy covers reported content.
- **B: configurable grace period, default zero.** The erasure job waits until the period ends. During the period, a holder of `message.review-reports` can read a deleted body only through a report entry. The deletion dialog states the period. The author's account deletion ends the period at once. This needs the "not before" time in the JOBS queue.
- **C: grace period only for messages of restricted users.** The bodies of a muted or suspended user stay for the period. This adds a rule that is hard to explain.

**Recommendation:** Option A. Close #2277 for 0.7.0 with a link to this record. If operators still need it after reports ship, add option B with a default of zero and a maximum of 7 days.

### 5. Key-shredding delay (#2276)

#2276 proposes a configurable delay before the keys of a deleted account are destroyed. The shredding request already makes all projections fail closed at once (ADR-007). No reviewer or operator can read the content during a delay, so a delay gives no evidence. It also gives no undo, because the request cannot be reversed.

- **A: no delay.** Keep the current behavior.
- **B: physical delay only.** The keys stay in the key store for the configured time. This increases the time in which a compromise of the key store exposes the content, and gives nothing in return.
- **C: cancellable deletion window.** The account is hidden for a time, and the user or an administrator can cancel the deletion. This needs a reversible request and changes the privacy boundary of ADR-007. It is account recovery, not moderation.

**Recommendation:** Option A. Close #2276 for 0.7.0 with a link to this record. If account recovery becomes a goal, record option C in its own FDR and ADR.

## Gates

All gates below are proposals.

- `message.review-reports` — read evidence and delete evidence. Server scope. See FDR-063.

## Related

- **ADRs:** ADR-007, ADR-123
- **FDRs:** FDR-004, FDR-008, FDR-018, FDR-021, FDR-040, FDR-056, FDR-062, FDR-063

## Open Questions

- Should a reviewer be able to export the evidence of one report, for example to send it to the police? Not in 0.7.0.
- Evidence text in a backup is encrypted, and the key encryption key is not in the backup, as for messages. Evidence attachments are not encrypted, like all attachments (ADR-007), and NATS-backed assets are in backups (FDR-040). Should evidence attachments be encrypted with the evidence key, so that a destroyed key also protects old backups?
