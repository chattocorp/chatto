# FDR-063: Message Reports

**Status:** Proposed
**Last reviewed:** 2026-12-02

## Overview

Message reports let members tell the moderators about a message that breaks the rules of the server. Reviewers see the reports in a queue and act on them. This is part of the moderation epic [#2275](https://github.com/chattocorp/chatto/issues/2275) and covers [#1003](https://github.com/chattocorp/chatto/issues/1003). Nothing in this record is implemented. It records the open decisions, with options and one recommendation for each. When the decisions are made, this record changes to **Planned** and describes only the selected design.

The restrictions that a reviewer can apply are in [FDR-062](FDR-062-member-restrictions.md). The evidence that a report keeps, and for how long, is in [FDR-064](FDR-064-moderation-evidence-and-retention.md).

## Current Behavior

- **No content access for operators (FDR-021, decisions 2 and 3).** Server administration shows metadata, never message content. FDR-021 says that a moderation tool that reads content needs a separate, auditable feature with explicit consent. Reports are this feature: the reporter consents for the message that they report.
- **DM moderation requires participation (FDR-007, decision 6).** `message.manage` applies in DMs only for participants. No permission lets a non-participant read or delete a DM message.
- **Message deletion (FDR-004).** The author, or a holder of `message.manage`, can delete a message. A placeholder without context disappears at once, and a durable job erases the body.
- **Protected roles (FDR-046).** `moderator` and `admin` grants apply only in privileged mode.
- **The Moderation page (FDR-019, decision 9; FDR-046)** lists active room suspensions and requires server-wide `room.remove-member`.

## Proposed Behavior

This section shows the behavior with all recommendations applied.

### Reporting

- Each message that the user can read has **Report message** in its context menu, except the user's own messages. Messages of bots can be reported. A report of a channel echo reports the original reply.
- The report dialog asks for a category and an optional note of up to 1,000 characters. The categories are **Spam**, **Harassment or hate**, **Illegal content**, and **Other**.
- After the report, the reporter sees a confirmation, and the message shows "You reported this message" to the reporter only. The reporter can withdraw an open report.
- A user can have one open report for each message. A user can have a maximum of 20 open reports. These limits stop a single user from filling the queue. The activity rate limits of [#2932](https://github.com/chattocorp/chatto/issues/2932) can replace the second limit later.
- A retracted message cannot be reported, because its body is gone (see FDR-064).
- The reported user does not learn about the report or the reporter.

### Review

- Server configuration gets a **Reports** page next to the Moderation page. It shows open reports first. A navigation badge shows the number of open reports to reviewers.
- Reports for the same message are one queue entry. The entry shows the evidence (FDR-064), the author, the room or "Direct message", the time of the message, and each report with its reporter, category, note, and time.
- For a channel room, the entry has a link to the message in the room. The link works only when the reviewer can read that room. For a DM, there is no link and no context: the reviewer sees only the reported message.
- A reviewer does not see reports of their own messages.
- From an entry, a reviewer can:
  - **Dismiss** with a reason.
  - **Delete the message.** This is the normal deletion of FDR-004.
  - **Restrict the author** with a mute, timeout, or suspension (FDR-062).
  - **Remove the author from the room**, with or without a room suspension (FDR-019).
- Each action closes all open reports of the entry and records the reviewer, the action, and the reason as a durable fact. The audit log (FDR-021) shows these facts.

## Open Decisions

### 1. Permissions

- **Report:** a new `message.report` permission at room, group, DM, and server scope. Fresh servers grant it to `everyone` at server scope. Upgraded servers get the same grant once (ADR-113). An operator who does not want reports denies it for `everyone`. This is the server switch that #1003 asks for, and an operator can also disable reports for one room or group.
- **Review:** a new `message.review-reports` permission at server scope. Fresh servers grant it to `moderator` and `admin`. Both are protected roles, so a reviewer must activate privileged mode to see reported content. The audit log records each activation (FDR-046).
- **Review by room group:** a group-scoped review permission would let group managers review reports of their own rooms. This adds a second queue filter and is not needed for 0.7.0.

**Recommendation:** `message.report` and server-scope `message.review-reports` with the defaults above.

### 2. Actions from a report

The review permission alone does not let a reviewer act. Each action needs its own permission: `message.manage` to delete, `room.mute-member` or `user.restrict` to restrict, `room.remove-member` to remove. The page shows only the actions that the reviewer can do.

There is one exception to decide. A reviewer cannot delete a DM message today, because `message.manage` in a DM requires participation (FDR-007, decision 6).

- **A: no exception.** A reviewer can restrict the author of a DM message, but cannot delete it. The DM participants can still delete it.
- **B: the review permission lets the reviewer delete the reported message, also in a DM.** The deletion applies only to a message that a participant reported. It does not give access to other DM messages.

**Recommendation:** Option B. The reporter is a participant and chose to share this message. Deleting it is the most common answer to a report, for example for a spam DM. Update FDR-007, decision 6, with this exception when the feature ships.

### 3. DM reports

- **A: same queue, same permission.** A DM report contains only the reported message and the reporter's note. The reviewer sees only what a participant chose to share.
- **B: a separate `message.review-dm-reports` permission.** Only selected reviewers see DM reports.
- **C: no DM reports.** DM participants can only block, leave, or ask a moderator outside Chatto.

**Recommendation:** Option A. The reporter's consent is the boundary, as FDR-021 requires. A second permission adds configuration for a small difference. Option C leaves DM abuse without a tool.

### 4. Reporter identity

- **A: visible to reviewers.** Reviewers can see repeated or retaliatory reports and can contact the reporter.
- **B: hidden from reviewers.** Reporters are better protected against a reviewer who is friends with the author.

**Recommendation:** Option A. Never visible to the reported user. The reporter's note is encrypted with the reporter's key (FDR-064).

### 5. Categories

- **A: note only**, as #1003 says.
- **B: a fixed category list and an optional note.** Reviewers can sort the queue, and the **Illegal content** category helps operators who must handle notices about illegal content under their local law.
- **C: categories that each server configures.** More flexible, but each server must set them up, and clients must translate custom text.

**Recommendation:** Option B with the four categories above. The categories are part of the public API, so a new category is an API change.

### 6. Reporter feedback

- **A: none.** The reporter sees only "You reported this message".
- **B: status.** The reporter sees "Reviewed" when the report closes, without the action.
- **C: status and action.** This tells the reporter about a restriction of another user, which is that user's private matter.

**Recommendation:** Option A for 0.7.0. Option B is a small later addition.

### 7. Notifying reviewers

- **A: badge only.** The navigation badge shows open reports.
- **B: notifications.** Each new report creates a notification for each reviewer.

**Recommendation:** Option A. On a busy server, notifications for each report would be too many. A reviewer can still ping `@moderator` in a room.

## Gates

All gates below are proposals.

- `message.report` — report a readable message. Room, group, DM, and server scope.
- `message.review-reports` — see the Reports page and reported content, dismiss reports, and delete a reported message, also in a DM. Server scope.

## Related

- **ADRs:** ADR-007, ADR-052, ADR-105, ADR-113
- **FDRs:** FDR-001, FDR-004, FDR-007, FDR-012, FDR-019, FDR-021, FDR-046, FDR-062, FDR-064

## Open Questions

- Should users be able to report a user profile, a room, or a whole DM conversation, and not only a message? Not in 0.7.0.
- Should bots be able to review reports, for example an automatic spam filter? They can with an explicit grant within their owner's authority, but the client needs no special support.
