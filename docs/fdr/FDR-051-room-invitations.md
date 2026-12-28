# FDR-051: Room Invitations

**Status:** Experimental
**Last reviewed:** 2026-12-22

## Overview

Room members with `room.invite` can invite existing human server members to a
channel room in a room group. The recipient accepts or declines in the room welcome screen.

## Behavior

- Conversations have no invitations. Use **Add people** or
  `RoomService.AddMember` for immediate membership (ADR-134, FDR-019).
  `CreateRoomInvitation` rejects conversation requests. Pending invitations
  to a conversation cannot be answered and give no directory access,
  list entry, attention or notification. A move into a group can make an
  unexpired invitation active again. Earlier invitation rows stay in history.
- In a room group, send invitations after room creation. A user who
  creates a room in a group gets a direct `room.invite` grant on that room
  only (FDR-019 Decision 18). The creator must still be a member to invite.
  An administrator can revoke the grant. `room.create` alone grants no
  invitation permission in other rooms. Conversations and their creators
  get no grant, also after a move into a group. In a private room in
  a group, members with invitation permission can open the invitation
  dialog from the top of the member list.
- The invitation dialog names the room and explains the seven-day response
  period. Senders can select several members as removable pills before sending.
  Search results include existing room members as disabled choices with an
  explanation, so senders can see why they cannot select them.
  If some invitations fail, successful recipients leave the selection and
  failed recipients remain available for retry.
- Invitations expire after seven days. A room and recipient can have one
  pending invitation. Sending it again does not extend its expiry or change
  its history choice.
- The member list of an active, non-universal channel room shows **Invited**
  when invitations are pending. This includes chat and voice rooms in a group.
  The section order is **Online**, **Bots**, **Invited**, then **Offline**.
  Empty sections stay hidden. Member search also finds invitees. They do
  not count as members, affect the room name or appear as room mention
  candidates. Their cards omit call indicators.
- Each dimmed invitee card opens the same user menu as a member card.
  Click, right-click or use the keyboard to open it. The menu omits room
  removal and moderation actions for invitees.
- The section omits deleted accounts and current members, including people
  who joined directly. It removes each person on acceptance, decline or expiry.
  A pending invitation stays visible if the recipient cannot currently accept it.
- Each new invitation adds one room activity row that names the sender and
  recipient. Existing invitations appear at their original time. Sending the
  same pending invitation again adds no row. A new invitation after decline
  or expiry adds a new row. Acceptance, decline and expiry do not change the
  original row or add an invitation outcome. Acceptance can still show a join.
- The row requires membership and full message read permission for that part
  of the room history. A restricted invitation includes its own row and
  later rows. If the recipient left or was removed after the invitation,
  only rows after the last departure are visible. The membership activity
  setting applies to current and past rows (FDR-019). The client hides
  a row if either profile is missing or deleted.
  The activity row cannot receive replies or reactions. The row itself
  does not count as a message or trigger a notification.
- In a private room, recipients can read messages only after they join.
  By default, they can then read conversations started after their invitation.
  If they left or were removed while it was pending, history starts after
  their last departure. Messages from the invitation period stay unread
  in the timeline when the recipient joins. They do not add an unread dot
  or trigger a notification. These rules also apply to invitations that
  were pending at the time of the upgrade.
  A sender with full history access without privileged mode
  can select **Include previous conversations**. Only the sender can read
  this choice. The server omits it from the recipient's API responses,
  realtime snapshots, and events. The welcome screen gives no indication
  of history access. Acceptance checks the sender's history access
  again when the invitation includes earlier conversations. See FDR-019.
- The sender must be a room member with `room.invite`. Acceptance
  checks that the sender
  still meets these conditions. Suspensions prevent acceptance.
- Acceptance grants membership without `room.join`. It does not grant message,
  attachment, or call permissions. A repeated acceptance does not join again
  after the recipient leaves.
- Invited rooms appear in their normal sidebar groups. This can make a group
  visible for the first time. The group shows only visible or invited rooms.
- Overview marks rooms with an active invitation as Invited. The recipient
  can select the room to open its invitation screen without `room.join`.
- An invitation icon identifies the room. Opening it shows the inviter,
  expiry, and Accept invitation and Decline buttons. Protected room content
  stays unavailable until the recipient joins.
- The inviter's badge opens their user menu. Decline requires confirmation.
  Decline and leave confirmations explain whether the user can join without
  an invitation or needs a new invitation. If an older server does not report
  rejoin authority, the leave confirmation says a new invitation may be needed.
- Decline and expiry remove the invitation entry. Ordinary room visibility
  rules still apply. A group with no visible content disappears.
- Invitations apply to human accounts in active, non-universal channel rooms.
  They do not apply to conversations, DMs, bot accounts, the sender, or existing members.
- Invitations use Push notification by default. Recipients can select
  Push notification, In-app notification, Unread dot, or Off at server, group,
  or room scope. Device permission and Do Not Disturb still apply.
- An invitation notification opens the room welcome screen. Opening the
  notification marks it Read; reading or deleting it does not accept or decline
  the invitation. Acceptance, decline, and expiry remove it from notification
  history. Unread dot attention lasts only while the invitation is pending.
- This version has no sender cancellation or reminder.

## Design Decisions

### 1. Invitations belong to the room

**Decision:** Show invitations in the room sidebar and welcome screen.
**Why:** The recipient can find the invitation where the room belongs.
**Tradeoff:** A group can appear before the recipient joins any of its rooms.

### 2. Keep invitation history independent of attention

**Decision:** Record creation, acceptance, and decline as durable domain facts,
with the acting account and time. Acceptance and membership change are atomic. Their projected state shares the
ServerContentView apply barrier and snapshot cohort (ADR-089).
**Why:** Invitation decisions must remain available for auditing and recovery.
**Tradeoff:** Notifications must follow invitation state. Reading or deleting
a notification does not change the invitation.

### 3. Preserve permission choices

**Decision:** Invitations bypass only the recipient's join permission.
**Why:** An invitation must not override an operator's message or call rules.
**Tradeoff:** A recipient can join a room without permission to read its messages.

### 4. All current members can see pending invitees

**Decision:** Each current member can see the recipient and expiry of every
pending invitation, including invitations sent before this change. Membership
alone is sufficient. A preview, an invitation, management rights or privileged
mode cannot replace it. Only the sender and recipient can read the invitation.
Only the sender can see the history choice.
Other members can see the invitation ID in the timeline and in the realtime
refresh event at creation, so access checks must never rely on its secrecy.

**Why:** Members can see who else has already been invited before they send
an invitation.

**Tradeoff:** Joining a room reveals outstanding invitations. Other members
receive a room-only refresh event without the actor, recipient or outcome.
Expiry needs a client timer. The server derives the list from existing facts
(ADR-033) and uses the same visibility rules for live delivery and replay
(ADR-091, ADR-093).

### 5. Show the original invitation in room history

**Decision:** Use the creation fact for the room timeline (ADR-089, ADR-090).
The sender and recipient appear together only within the reader's history
access. The row omits the history choice, expiry and status.

**Why:** Members can see who invited someone even after the invitation ends.
**Tradeoff:** Hiding activity changes display only. A reader with history
access can still retrieve the event from the timeline API.

## Gates

- `room.invite`: available at server, group, and room scope. The sender also
  needs membership. The permission does not require privileged mode. A temporary
  owner override does not replace the grant because the invitation outlives
  the sending session.
- Fresh servers grant it to the default admin role only. Existing servers need
  an explicit grant. `room.manage` does not include it.
- A new grouped room created by a user stores a direct `room.invite` allow
  for its creator at room scope. Existing rooms get no grant on upgrade.

## Related

- **ADRs:** ADR-033, ADR-087, ADR-111, ADR-113, ADR-134
- **FDRs:** FDR-001, FDR-012, FDR-017, FDR-019
- **Issues:** [#1013](https://github.com/chattocorp/chatto/issues/1013), [#4090](https://github.com/chattocorp/chatto/issues/4090)

## Notification rollout

Notification delivery starts with invitations sent after the server enables
this feature. Existing pending invitations remain available in the sidebar;
they do not receive a notification retroactively.
