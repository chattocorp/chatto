# FDR-064: Content Safety

**Status:** Proposed
**Last reviewed:** 2026-12-02

## Overview

Content safety lets members **report** a channel-room or DM message, gives moderators a **queue** of reported messages, and lets moderators and operators **act** on them. The report keeps the message as evidence, so that an author cannot remove it before a moderator sees it. This record is part of the moderation epic [#2275](https://github.com/chattocorp/chatto/issues/2275) and covers [#1003](https://github.com/chattocorp/chatto/issues/1003) and [#2277](https://github.com/chattocorp/chatto/issues/2277). Nothing in it is implemented. For each feature it records the approach options, whether to build it, and a release. When the decisions are made, this record changes to **Planned** and describes only the selected design.

Member tools are in [FDR-062: Personal Safety](FDR-062-personal-safety.md). Account and server tools are in [FDR-063: Server Safety](FDR-063-server-safety.md).

## Current Behavior

- **No content access for operators (FDR-021, decisions 2 and 3).** Server administration shows metadata, never message content. FDR-021 says that a moderation tool that reads content needs a separate, auditable feature with explicit consent. Reports are this feature: the reporter consents for the message that they report.
- **DM moderation requires participation (FDR-007, decision 6).** `message.manage` applies in DMs only for participants. No permission lets a non-participant read or delete a DM message.
- **Message deletion (FDR-004, decisions 6 and 7; ADR-007).** The author, or a holder of `message.manage`, can delete a message. A placeholder without context disappears at once. A durable job erases the body from the event log. Attachments are deleted when they belong to that exact message.
- **Per-user encryption (ADR-007).** Message bodies and attachment descriptions are encrypted with the author's key. Wrapped data keys are in backups. Key encryption keys are in a separate store that backups exclude.
- **Protected roles (FDR-046).** `moderator` and `admin` grants apply only in privileged mode, and the audit log records each activation.
- **The Moderation page (FDR-019, decision 9)** lists active room suspensions and requires server-wide `room.remove-member`.

## Features

### Report a message

- Each message that the user can read has **Report message** in its context menu, in channel rooms and DMs, except the user's own messages. Messages of bots can be reported. A report of a channel echo reports the original reply.
- The report dialog asks for a category and an optional note of up to 1,000 characters. The categories are **Spam**, **Harassment or hate**, **Illegal content**, and **Other**.
- After the report, the reporter sees "You reported this message" on the message. The reporter can withdraw an open report.
- A user can have one open report for each message and a maximum of 20 open reports. The activity rate limits of [#2932](https://github.com/chattocorp/chatto/issues/2932) can replace the second limit later.
- The reported user does not learn about the report or the reporter.

### Review queue

- Server configuration gets a **Reports** page next to the Moderation page. Open reports come first. A navigation badge shows the number of open reports to reviewers.
- Reports of the same message are one queue entry. The entry shows the evidence, the author, the room or "Direct message", the time of the message, and each report with its reporter, category, note, and time.
- For a channel room, the entry links to the message in the room. The link works only when the reviewer can read that room. A DM entry has no link and no context: the reviewer sees only the reported message.
- A reviewer does not see reports of their own messages.

### Act on a report

- From an entry, a reviewer can:
  - **Dismiss** with a reason.
  - **Delete the message** (FDR-004).
  - **Remove the author from the room**, with or without a room suspension (FDR-019).
  - **Suspend** or **deactivate** the author (FDR-063).
  - **Delete evidence** at once, for example for content that the server must not keep.
- Each action closes all open reports of the entry and records the reviewer, the action, and the reason as a durable fact. The audit log (FDR-021) shows these facts.
- The page shows only the actions that the reviewer has the permissions for.

### Evidence

- The first report of a message makes a copy of it as evidence: the body, the attachment descriptions, and the attachments with their derivatives. Later reports of the same message use this copy.
- The evidence is encrypted with a key of the queue entry, not of the author. The key works like a per-user key (ADR-007).
- When the author or a moderator deletes the message, it disappears for everyone, as today. The evidence stays.
- When the author's account is deleted, the evidence stays and shows the author as a deleted user. When the reporter's account is deleted, the reporter's note is erased with the reporter's keys, and the report keeps only its category.
- 90 days after the entry closes, a durable job destroys the evidence key and deletes the evidence attachments.
- Evidence is not in the search index, the realtime stream, notifications, or logs. Logs and job payloads contain only opaque IDs.

## Open Decisions

### 1. Build these features?

| Feature                          | Build? | Release | Why                                                          |
| -------------------------------- | ------ | ------- | ------------------------------------------------------------ |
| Report a message (rooms and DMs) | Yes    | 0.7.0   | The base of content moderation.                              |
| Review queue                     | Yes    | 0.7.0   | Reports without a queue have no use.                         |
| Act on a report                  | Yes    | 0.7.0   | Uses existing actions, except the DM deletion of decision 3. |
| Evidence copy                    | Yes    | 0.7.0   | Without it, an author can delete a message before review.    |
| Deletion grace period (#2277)    | No     | —       | See decision 7.                                              |

**Recommendation:** As in the table.

### 2. Permissions

- **Report:** a new `message.report` permission at room, group, DM, and server scope. Fresh servers grant it to `everyone` at server scope. Upgraded servers get the same grant once (ADR-113). An operator who does not want reports denies it for `everyone`, for the server, a group, or a room. This is the switch that #1003 asks for.
- **Review:** a new `message.review-reports` permission at server scope. Fresh servers grant it to `moderator` and `admin`. Both are protected roles, so a reviewer must activate privileged mode to see reported content.
- **Act:** each action needs its existing permission: `message.manage` to delete, `room.remove-member` to remove, `user.manage-accounts` to suspend or deactivate. `message.review-reports` covers dismiss and delete evidence.

**Recommendation:** Use these permissions. A group-scoped review permission for group managers is not needed for 0.7.0.

### 3. Deleting a reported DM message

A reviewer cannot delete a DM message today, because `message.manage` in a DM requires participation (FDR-007, decision 6).

- **A: no exception.** A reviewer can suspend or deactivate the author, but cannot delete the message. The participants can delete it.
- **B: `message.review-reports` lets the reviewer delete the reported message, also in a DM.** It applies only to a message that a participant reported, and it gives no access to other DM messages.

**Recommendation:** Option B. The reporter is a participant and chose to share this message, and deletion is the most common answer to a report. Change FDR-007, decision 6, when this ships.

### 4. DM reports

- **A: same queue and permission.** A DM report contains only the reported message and the reporter's note.
- **B: a separate `message.review-dm-reports` permission.**
- **C: no DM reports.** Members can only use the personal tools of FDR-062.

**Recommendation:** Option A. The reporter's consent is the boundary that FDR-021 requires. Option C leaves DM abuse without a moderator.

### 5. Reporter identity and categories

- Reporter identity: visible to reviewers, so that they can see repeated or retaliatory reports. Never visible to the reported user. The alternative, hidden from reviewers, protects the reporter better but hides abuse of reports.
- Categories: a fixed list and an optional note. The **Illegal content** category helps operators who must handle notices about illegal content under their local law. A list that each server configures is more flexible, but clients cannot translate it.
- Reporter feedback: none in 0.7.0. A later "Reviewed" status is a small addition. The action stays private, because it concerns another member.
- Reviewer notification: the navigation badge only. One notification for each report would be too many on a busy server.

**Recommendation:** Use these rules.

### 6. Evidence: what to keep, which key, how long

- **What:** a reference only is useless when the author deletes quickly. Text only misses images, which are a common form of abuse. **Recommendation:** text and attachments.
- **Which key:** with the author's key, the author's account deletion erases the evidence, so an abuser can remove it. With a key for each queue entry, the evidence survives until its retention ends. **Recommendation:** a key for each queue entry. This is a deliberate exception to "account deletion makes all my content unreadable". The account-deletion dialog, the privacy information of the server, and the release notes must say so.
- **How long:** fixed 90 days after the entry closes, configurable later if operators ask. **Delete evidence** removes it earlier. **Recommendation:** fixed 90 days. The retention job needs the "not before" time in the JOBS queue (FDR-063, decision 3).
- **Backups:** evidence text in a backup is encrypted, and the key encryption key is not in the backup. Evidence attachments are not encrypted, like all attachments, and NATS-backed assets are in backups (FDR-040). **Recommendation:** accept this for 0.7.0, as for normal attachments.

### 7. Message-deletion grace period (#2277)

#2277 proposes to keep the body of a deleted message for a configurable time. This conflicts with FDR-004 (decision 6) and ADR-007, because deletion would no longer erase the body at once. It also gives little: a placeholder without context disappears at once (FDR-004, decision 7), so no member can report a message after its deletion. The evidence copy already keeps all content that someone reported before the deletion.

**Recommendation:** Do not build it. Close #2277 with a link to this record. Delayed crypto-shredding (FDR-063) covers the account-level undo.

## Gates

- `message.report` (proposed) — report a readable message. Room, group, DM, and server scope.
- `message.review-reports` (proposed) — see the Reports page and evidence, dismiss reports, delete evidence, and delete a reported message, also in a DM. Server scope.
- `message.manage`, `room.remove-member`, `user.manage-accounts` (exist) — the other actions from a report.

## Related

- **ADRs:** ADR-007, ADR-052, ADR-105, ADR-113, ADR-123
- **FDRs:** FDR-004, FDR-007, FDR-008, FDR-012, FDR-018, FDR-019, FDR-021, FDR-040, FDR-046, FDR-056, FDR-062, FDR-063

## Open Questions

- Should members be able to report a user profile, a room, or a whole DM conversation? Not in 0.7.0.
- Should a reviewer be able to export the evidence of one entry, for example for the police? Not in 0.7.0.
