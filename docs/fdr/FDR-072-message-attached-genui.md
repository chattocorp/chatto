# FDR-072: Message-Attached GenUI

**Status:** Planned
**Last reviewed:** 2026-12-25

## Overview

A human or bot can attach one view to their own message at creation or later. People can act on it
without posting another message. The first example is a deterministic
[Poll Bot](https://github.com/chattocorp/chatto/issues/4277). The bot
decides who can vote and what results each person can see.

## Behavior

- An authorized API client can attach UI to its own message and update
  views at any time, even when the author can no longer edit the text.
  Authors and moderators can permanently remove the attachment. In an
  archived room, no one can attach, update or remove views.

- Alice mentions Poll Bot with a question and two options. The bot replies
  with the question as ordinary message text and buttons for Pizza and Sushi.
  Both Alice and Bob can read the message and see the shared choices.
- Alice chooses Pizza. The bot receives her verified identity and choice.
  Alice sees the totals and her selection. Bob still sees the choices.
  His client receives no results.
- Bob chooses Sushi. Both see one vote for each option. Alice sees her
  own selection and Bob sees his. The tally counts each voter once.
- Opening a thread reply through its room echo shows the same poll.
  Reloading or reconnecting restores each reader's latest available view.
- A personal view replaces the shared view in full. When the bot explicitly
  clears Alice's view, she sees the shared view if one exists. Clearing
  only the shared view leaves personal views in place.
- While an action is pending, the client prevents repeated activation.
  If the view changed, the client refreshes it and asks the user to review
  the new choices. If the result is uncertain, it says so. It never silently
  repeats a vote or claims success from a button press alone.
- A click sends the author the actor identity, action and exact view the
  actor used. All connected author sessions can receive it. A human or bot
  account can be the author or the reader.
- If the application is offline, a click can have no effect. Chatto does
  not replay it on reconnect. A successful submission never confirms a vote.
  The application decides how to handle repeated clicks and updates the UI.
- If Chatto cannot recover a view safely, the message text remains and the
  controls are unavailable. Older clients show the ordinary text. No one
  needs to contact a third-party website to see or use the controls.
- The prototype supports at most 128 personal results per message. Large
  views or reserved places for cleared views can reduce this number.
- If the bot cannot update a view because the poll has reached capacity,
  the last display remains. An update failure does not tell the voter
  whether the bot recorded their vote.
- A report covers the ordinary message text. It cannot reconstruct the
  interactive view that the reporter saw.
- Editing the message text preserves the attachment. Removing the attachment
  ends interaction everywhere. Deleting the message removes its views from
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
  current authority. Only the author can replace views. Permanent removal
  prevents reattachment. Publishing does not grant access to personal results.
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
