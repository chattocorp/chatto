# FDR-075: Message-Attached GenUI

**Status:** Experimental
**Last reviewed:** 2026-12-28

## Overview

A human or bot can attach one view to their own message at creation or later. People can act on it
without posting another message. The first example is a deterministic
[Poll Bot](https://github.com/chattocorp/chatto/issues/4277). The bot
decides who can vote and what results each person can see.

## Behavior

- Render v1 components inline after any message text, before file
  attachments. Chatto draws one padded frame around each view, including
  UI-only messages. Keep the frame during live updates. Leave ordinary
  message text and attachments outside it. Rows wrap. Show the author. A message can have only UI.
  For UI-only messages, use “Interactive message” in previews and desktop
  alerts with a loaded message. Never copy a view into a preview or a report.
  Push alerts can omit the body. Older clients can show a deleted message.
- Show a status badge with a text label and a key-value list as ordered
  terms and descriptions. Show the current and maximum values for
  measurements and task progress. For a task with no known total,
  indicate activity without reporting a percentage.
- Refresh visible messages and mounted views on reconnect, including new UI.
  Confirm removal with a fresh read. A delayed notice must not hide a new
  attachment or delete a live poll. Keep local edits through a delayed notice if the same
  attachment and fields remain. Discard edits on a new attachment even
  when it reuses the same form and field names.
  Keep controls visible during ordinary
  refreshes. Clear private content on access loss, deletion or a session change.
  Keep keyboard focus on a surviving action. If it disappears, focus the
  updated group unless the reader has moved elsewhere.

- An authorized API client can attach UI to its own message and update
  views at any time, even when the author can no longer edit the text.
  Authors and moderators can remove the attachment. The author can attach UI again. In an
  archived room, no one can attach, update or remove views.

- Alice mentions Poll Bot with a question and two options. The bot replies
  with a UI-only message that shows the question and buttons for Pizza and Sushi.
  Both Alice and Bob can read the message and see the shared choices.
- Alice chooses Pizza. The bot receives her verified identity and choice.
  Alice sees the totals and her selection. Bob still sees the choices.
  His client receives no results.
- Bob chooses Sushi. Both see one vote for each option. Alice sees her
  own selection and Bob sees his. The tally counts each voter once.
- **Change vote** opens a personal form. The previous choice counts until
  the voter selects a replacement. **Cancel** returns to the current totals.
  Poll Bot accepts 24 voters per poll to bound the size of each update.
  At capacity, new readers see that the poll is full. Voters can still
  change their choices.
- Opening a thread reply through its room echo shows the same poll.
  Reloading or reconnecting restores each reader's latest available view.
- A personal view replaces the shared view in full. When the bot explicitly
  clears Alice's view, she sees the shared view if one exists. Clearing
  only the shared view leaves personal views in place.
- While an action is pending, all controls in the document are disabled.
  After five seconds without a replacement, re-enable them and explain that
  the application did not confirm the action.
  If the view changed, the client refreshes it and asks the user to review
  the new choices. If the result is uncertain, it says so. It never silently
  repeats a vote or claims success from a button press alone.
- A click sends the author the actor identity, action and exact view the
  actor used. All connected author sessions can receive it. A human or bot
  account can be the author or the reader.
- If the application is offline, a click can have no effect. Chatto does
  not replay it on reconnect. A successful submission never confirms a vote.
  The application decides how to handle repeated clicks and updates the UI.
- If Chatto cannot recover a view safely, show any ordinary text and
  indicate that the controls are unavailable. No one
  needs to contact a third-party website to see or use the controls.
- The prototype supports at most 128 personal results per message. Large
  views or reserved places for cleared views can reduce this number.
- If the bot cannot update a view because the poll has reached capacity,
  the last display remains. An update failure does not tell the voter
  whether the bot recorded their vote.
- A report can contain an empty message body. It cannot reconstruct the
  interactive view that the reporter saw.
- Editing the message text preserves the attachment. Removing the attachment
  ends interaction everywhere. A message left without content uses the
  existing empty-message display. Deleting the message removes its views from
  ordinary use immediately, even when erasure is delayed.

### Forms and private poll creation

[Draft v1 forms](https://github.com/chattocorp/chatto/issues/4319) appear in messages. Other surfaces and slash
commands are separate work.

- Show fields vertically in a form unless a row groups them. Use visible
  labels. A section groups content under a title. In groups of repeated
  alternatives, show a common label and a number for each entry. Keep
  each field's accessible name. Show individual labels for mixed required
  and optional entries. Align action bars at the end and wrap on narrow
  screens. Identify each submit button and its recipient in the form
  footer. Keep this notice separate from ordinary actions.
  Associate plain-text hints and errors with the field. Keep focus
  and selection on a surviving field across updates and reconnects. If a
  field disappears, move focus within the form when possible. Enter must
  never choose a button by its position. Enter in a textarea adds a line.
- Use radio buttons or a dropdown for one choice and checkboxes for
  independent options. Allow people to clear an optional choice. Keep edits
  local until explicit submission. An unanswered required choice or
  unchecked required box blocks submission. Focus the first invalid control.
- Keep edits through scrolling, unmount and room navigation in the same
  session, subject to memory limits. The original and its echoes share
  edits and pending state. Separate setup messages never share edits.
  A page reload can lose local text. Other devices see published defaults.
- Disable the entire document across copies while an action is pending.
  A refresh with the same view ID does not confirm delivery. A replacement
  ends the wait. Keep edits on a timeout or stale submission, refresh stale
  views and never resubmit automatically.

For [Poll Bot](https://github.com/chattocorp/chatto/issues/4324), each
request starts a separate setup.

1. The bot posts its own reply with a shared message such as “A poll is
   being prepared.” It then publishes a personal form for the initiator.
   Other readers see only the shared message. If the second write fails,
   the information stays visible. Check the latest revision and setup
   state before retrying. Never edit the user's request.
2. **Add option** sends no entries. The bot adds a field
   with a fresh name and keeps existing names and the form ID. Only
   the client holds the text until the initiator selects **Create poll**.
3. **Create poll** validates all enabled fields. The bot checks the
   question and options. Return errors only in the initiator's view.
   On success, publish the accepted question and options to the room
   and clear the personal setup view in one conditional update of that
   reply. Do not post a second poll.
4. **Cancel** sends no values and retracts the bot's setup reply.

The bot checks the initiator on every action and deduplicates interaction
IDs. Record the first terminal decision per setup message before applying it.
Retry unfinished work against the current publication. Distinct clicks,
including a race between creation and cancellation, cannot change the
decision or create another poll.

## Design Decisions

### 1. One conversation item, different views

**Decision:** A reader sees one complete view of a message at a time.
**Why:** People can discuss the same poll without disclosing personalized
results to other readers.
**Tradeoff:** The bot must refresh each personal result when the totals change.

### 2. Remember the last display

**Decision:** Chatto retains the latest views across ordinary restarts
(ADR-139). The application keeps its own records of accepted actions.
**Why:** People can read the last results while the bot is disconnected.
**Tradeoff:** The last display can be stale. Missing state cannot safely
restore the original choices.

## Gates

- Authors need membership, message access and `genui.publish`. New messages
  also need posting permission. Bots need explicit grants within their owner's
  current authority. Only the author can replace views. To prevent reattachment, revoke publication access or delete the message.
  If the view is lost, the message has no UI until the author publishes again. Publishing does not grant access to personal results.
- In an active room, members who can read the message can use the enabled
  controls in their current view. An archived room is read-only.
- Reading follows the message's current access rules. A personal view cannot
  open a restricted thread. On loss of access the client removes the view.
- A moderator with effective `message.manage` can remove the attachment
  while the room is active.
  This authority does not let the moderator act as the bot.

### Form acceptance checks

| Exercise                                                                 | Expected result                                                                                   |
| ------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------- |
| Start two setups, edit one through an echo, navigate away and return.    | Only that original and its echo share the edit.                                                   |
| Clear a default, add an option, reconnect and replace the defaults.      | The cleared field stays empty. Untouched fields update. Focus stays on the active field.          |
| Change a radio group to a dropdown, then remove the selected option.     | Keep the choice across the layout change. Use the replacement default when the option disappears. |
| Remove and restore a field, then change the form ID.                     | Removed text stays gone. A new form starts from defaults.                                         |
| Remove and reattach the same form while a reader is offline.             | On reconnect, the reader sees the new defaults, even after scrolling away and back.               |
| Revoke access, sign out, switch accounts, retract or remove the UI.      | Private edits disappear and do not return on remount.                                             |
| Add an option, then submit from the initiator account.                   | Add sends no values. Only the author receives the submission.                                     |
| Lose the response, deliver a late update or submit against a stale view. | No automatic retry occurs. Surviving edits remain available.                                      |
| Repeat creation or race it against cancellation.                         | One setup ends in one poll or one retraction.                                                     |

## Related

- **ADRs:** ADR-139
- **FDRs:** FDR-003, FDR-004, FDR-038, FDR-039, FDR-052, FDR-069
- **Issues:** [Action delivery](https://github.com/chattocorp/chatto/issues/4273) and [GenUI identity, audience and retention](https://github.com/chattocorp/chatto/issues/4271)
