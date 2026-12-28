# FDR-075: Message-Attached GenUI

**Status:** Experimental
**Last reviewed:** 2026-12-28

## Overview

A human or bot can attach one view to their own message at creation or later. People can act on it
without posting another message. The first example is a deterministic
[Poll Bot](https://github.com/chattocorp/chatto/issues/4277). The bot
decides who can vote and what results each person can see.

## Behavior

- Render the six v1 primitives inline after any message text, before file
  attachments. Chatto draws one padded frame around each view, including
  UI-only messages. Keep the frame during live updates. Leave ordinary
  message text and attachments outside it. Rows wrap. Show the author. A message can have only UI.
  For UI-only messages, use “Interactive message” in previews and desktop
  alerts with a loaded message. Never copy a view into a preview or a report.
  Push alerts can omit the body. Older clients can show a deleted message.
- Refresh visible messages and mounted views on reconnect, including new UI. Keep controls visible during ordinary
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

## Related

- **ADRs:** ADR-139
- **FDRs:** FDR-003, FDR-004, FDR-038, FDR-039, FDR-052, FDR-069
- **Issues:** [Action delivery](https://github.com/chattocorp/chatto/issues/4273) and [GenUI identity, audience and retention](https://github.com/chattocorp/chatto/issues/4271)
