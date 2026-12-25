---
type: feature
---

The sidebar now shows a room group when you have joined one of its rooms, have an invitation to one, are viewing one, or when the group has a sidebar link. Managers see the same groups as members. Find rooms in other groups in the room directory: select **Rooms** in the sidebar.

If you manage a room group, arrange its rooms and links on the new **Layout** tab of the group settings. The sidebar no longer has layout tools. To open the settings, right-click or long-press the group in the sidebar and select **Group settings**, or use the settings button of the group in the room directory. The tab also works on touch devices and for managers of a single group. It shows all rooms of the group, also private rooms that you are not a member of. There you can also create rooms and links, move them to other groups that you manage, and unarchive rooms. When you create or edit a link, the form shows any error under the label or URL before you save. Changes save immediately.

**Server Admin → Rooms** now lists the room groups. Create, order and delete groups there, and open a group to arrange its rooms. You can also delete an empty group in the **General** tab of its settings. If an older version left a deleted room in a group, the server now removes it at start, so that you can delete the group.

For integrations, use `AdminRoomLayoutService.GetRoomGroupLayout` to read the complete layout of one room group with `room.manage` in that group. `viewer_can_manage_room` on each room shows if the caller can manage it. Servers advertise this method as `roomGroupLayout`.
