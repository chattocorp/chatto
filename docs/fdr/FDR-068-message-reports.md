# FDR-068: Message Reports

**Status:** Active
**Last reviewed:** 2026-12-22

## Overview

Members can ask server moderators to review a specific message. Moderators work from a shared inbox under **Moderation**. The inbox contains one moderation case per reported message. One decision closes the case. This first version covers messages only, including messages from bots.

## Behavior

### Report a message

- Choose **Report message** on another author's readable message in a room, a conversation or a DM. A reply shown in the main timeline refers to the same message as the reply in its thread.
- Select **Spam**, **Harassment or hate**, **Illegal content** or **Other**. Optionally add up to 1,000 characters of context.
- The dialog keeps the content version that the member selected. Reject a report if the visible version changed before submission. The member must review the new version before reporting it.
- Before submission, the dialog explains that server moderators receive the message, attachments, reporter identity, reason and note. The author receives no report details or notification.
- Confirm receipt. A member can report each version of a message once while the case is open. A repeated submission for the same version has no effect. A report alone never hides the message or penalizes the author.

### Review reports

- The active **Reports** tab under **Moderation** shows the number of open cases available to the reviewer. Keep all reports about one message in one case, even after an edit.
- Reload the open reports every 30 seconds. One refresh action in the page header reloads the visible list, either reports or room suspensions.
- When the server sets the retention period to zero days, show a notice in the Reports tab, even when the inbox is empty. Explain that editing or deleting a message immediately ends access to the reported version.
- Show the reported content and attachments, author, message time and room or **Direct message**. Show each reported version once, in order of first report. Show its edit time if available. Put each reporter, reason, note and report time below the version that the member reported. A reviewer cannot review their own messages.
- When a version expires, keep the author and timestamps visible. If private case data cannot be read, show a separate warning for that case and offer only dismissal. Keep the rest of the inbox usable. Show a service failure for errors that affect the whole inbox.
- Link to the original message only when the reviewer can read the room. A DM report never links to the conversation or reveals adjacent messages.
- Choose **Dismiss** or select one available measure from **Take action**. Optionally give an internal reason before you confirm. **Dismiss** leaves the message and account unchanged. **Delete message** removes the message. **Remove from Room** removes the author from that room. **Deactivate account** deactivates the author's account.
- A successful decision closes all reports in the case. If another report arrives before confirmation, reject the stale decision and refresh the case. A failed action leaves the case open. Record who decided, when, the action and the optional reason. Do not send that reason to the author. The event log shows the completed action with the usual event metadata. It omits the private reason, reported message, author and reporter references, and key material.

## Design Decisions

### 1. One decision per case

A case identifies the target. Each report records one member’s concern and refers to the evidence for that version. A decision selects exactly one action and can include a private reason. Each action owns its parameters. Each decision has its own availability state (ADR-120). Show only actions that the server marks as allowed. The server checks availability again before it accepts a decision. There is no assignment, separate case history, internal discussion, combined action or separate close step. Further moderation uses the existing tools.

### 2. Limit disclosure to the reported message

The reporting member explicitly shares one message. Reviewers can inspect that evidence even without room access. They do not gain access to the rest of the conversation. This preserves the content boundary in FDR-021. Reports about profiles, whole conversations and previously deleted messages are outside this version.

### 3. Reference the reported version

Store a reference to the exact body event. Resolve the original text, descriptions and message-owned files on each authorized review. Never copy them or their keys into the case. A later edit cannot change the reference or share another version. Encrypt reporter identities, notes, categories and version references with a case key.

Closing the case, including dismissal, immediately removes it from the inbox and ends access to its reports. The shared retention period starts at closure. Later changes to `core.deletion_grace_days` do not change this deadline. A durable job destroys the case key when the period ends, or immediately for zero days. It retries even if nobody opens the inbox again. The decision remains in the audit record.

The moderation projection holds encrypted submissions for open cases. Group submissions by body event ID when reading a case. Each version contains its reports in order of receipt. Omit the content when it is unavailable. Authorize a download for one open case, version and attachment. Stream the original object in a single pass.

FDR-066 and FDR-069 govern availability. The delay starts at removal or replacement, regardless of report time. A current message has no review deadline while it remains available. When content expires or is missing, show that the version is unavailable. Keep its reports and notes visible until the decision. Allow message deletion only when the current version is among the available reported versions. Never substitute a later version. Keep private details out of search, notifications, public events and logs.

### 4. Commit the decision and the action together

The Moderation Service accepts reports, lists cases, serves private evidence and resolves cases. The message, room and account commands still enforce their own rules. The case ID identifies the single decision. Commit the decision and the action together and link the decision to the action event. Dismissal needs no action event and does not depend on loading the message or its attachments. A change to another message cannot invalidate the decision. If two reviewers decide at the same time, only one decision can succeed. A retry or restart cannot apply a second action.

## Gates

- Members can report only messages that they can read.
- Only members with the moderator, admin or owner role active in privileged mode can see the inbox and dismiss reports.
- Deletion requires effective `message.manage` rights, including in DMs. A reviewer can delete a reported DM message through the inbox only. This narrow exception to FDR-007 does not grant general DM moderation rights.
- Removal requires `room.remove-member` and applies only where room removal is available. Account deactivation requires `user.manage-accounts`. Existing restrictions on targets still apply.

## Related

- **ADRs:** ADR-007, ADR-113, ADR-120, ADR-141
- **FDRs:** FDR-004, FDR-007, FDR-018, FDR-019, FDR-021, FDR-046, FDR-065, FDR-066, FDR-069
- [Message reports](https://github.com/chattocorp/chatto/issues/1003), [Moderation and safety](https://github.com/chattocorp/chatto/issues/2275)
