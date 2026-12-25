---
type: feature
---

The sidebar now has a **Rooms** entry below **Overview**. It opens the room directory, where you can find and join rooms. Each room group is a panel with a row for each room. A row shows the room's description, its member count ("Everyone" for universal rooms) and whether you joined it. If you can create rooms in a room group, its panel has a **New room** button, also when the group is not in your sidebar. The **New room** button above the room list opens the dialog directly when you can create rooms in one group. Otherwise, it shows a menu of those groups.

Search the room directory to see one list of matching rooms from all groups, with the best match first. The search uses names, group names and descriptions. Word order, accents and hyphens do not matter. If no public room has the name that you searched for, select **New room “…”** below the results to create it. When you open a room and go back, your search and position are still there. **Join all** shows how many rooms you join, and asks for confirmation for more than five rooms. It joins only rooms that the directory shows with **Join**.

**New room** now names its room group. Enter the room name, choose who can join (public or private) and choose **Chat room** or **Voice room**. After you create the room, you can invite people before it opens. The **+** of a room group in the sidebar opens the dialog directly.

If you can start direct messages, select **New conversation** in Direct Messages to start a private group conversation. The people you select join immediately. If you cannot add someone, retry in the same conversation. In a one-to-one direct message, choose **Add people** to start a separate group conversation. Your direct messages stay private.

Chatto shows a three-person icon next to the names of the other participants. In conversations with more than 10 members, you see two names and a count, for example "Ana, Ben and 9 others". When the last member leaves, Chatto archives the conversation and keeps its history. New messages use your **Direct messages** notification setting.

The sidebar lists direct messages and group conversations together. The one with the most recent message you can read appears first. Thread replies count.

Select the bell in a room, direct message or group conversation to change your notifications. You can also right-click or long-press the room in the sidebar. Choose which messages notify you, turn off notifications for messages and reactions, or use the group or server settings again. Calls keep their own settings. Room invitation settings apply only to rooms in a group.

Participants can use **Add people** above the member list and remove other participants, even the person who started the conversation. When membership activity is visible, the timeline shows who added or removed each person. You can add someone again after they leave or you remove them. Moderators can also choose **Moderate…** to give a reason and optionally suspend the person. The conversation history keeps the moderator and reason private.

Create private rooms in room groups. People join by invitation or when a manager adds them. A closed lock identifies these rooms. The name is optional, and managers can remove it later. Chatto then shows the names of its members. A private room can also use a name that another room has. Public room names stay unique.

When you create a public or private room in a room group, you can manage it and invite people to it. Chatto gives you these permissions for your new room only. Administrators can remove them. Conversations and rooms that existed before the upgrade do not get them. To let members create and manage their own rooms, allow `room.create` in a room group.

Choose **Default room** in a public channel's visibility settings to let new people join automatically if they have permission. They can leave at any time. Existing members and bots stay out unless they join separately. Fresh servers start with **general** as a default room.

To turn universal on or off, you now need permission to manage the server as well as the room. Change it in the room settings after you create the room. The `RoomService.CreateRoom` and `UpdateRoom` APIs apply the same rule.

`RoomService.JoinRoomGroup` now skips rooms that the caller cannot list and rooms with a pending invitation. `JoinRoom` still joins a room by its ID when `room.join` allows it.

Clients can build titles for unnamed private rooms directly from room group responses. Only members of the room receive the IDs for its title.

For integrations, use `RoomService.AddMember` to add people to a conversation. `CreateRoomInvitation` only works for rooms in a group. Read `added_by_user_id` on timeline joins to show who added a person.

If you regenerate API clients, use `RoomTimelineUserJoinedEvent` for `user_joined_room` and `RoomTimelineUserLeftEvent` for `user_left_room`. These fields previously used `RoomTimelineRoomEvent`. The binary wire format remains compatible with existing clients and servers.
