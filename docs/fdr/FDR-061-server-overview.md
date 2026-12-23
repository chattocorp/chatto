# FDR-061: Server Overview

**Status:** Active
**Last reviewed:** 2026-12-22

## Behavior

The server Overview at `/chat/{server}/overview` is the home page of a server. A member opens it from the sidebar **Overview** entry, or lands on it when the app has no last room for the server ([FDR-026](FDR-026-last-room-memory.md)). The page shows these sections from top to bottom:

1. **Identity.** The banner, logo, name, and description of the server. The banner shows complete in the center of a full-width band, and the band continues the colors at the left and right edges of the banner. A server without a banner shows the gradient of its name.
2. **Setup reminder.** Members with the server-management permission see a list of the empty public profile fields: logo, banner, description, and welcome message. The reminder links to the General settings. It goes away when the profile is complete.
3. **Welcome and message of the day.** The welcome message and the message of the day, rendered with the message renderer, so links to Chatto rooms, servers, and messages show as pills. The message of the day also stays in the application header, with the same pills. The header shows only its first line; the dialog that opens from it shows the complete message. Administrators edit both messages in the General settings with the composer editor that they selected for messages, which shows the same pills.
4. **Happening now.** One panel with a row for each active call in a joined room, with its participants and a **Join** action. The action opens the room with its call panel. A **Catch up** card lists up to five joined channel rooms with unread messages or notifications. Rooms with important notifications come first. The room name opens the room. Each notification badge opens the newest notification that it counts, as the sidebar badges do. Direct messages have their own card: the five most recent conversations with messages, with the same unread markers and notification badges.
5. **Rooms to join.** A panel with at most five rooms that the member has not joined and can join or is invited to. Universal rooms and rooms that the member cannot join are not in it. Invited rooms come first, by name. Then come at most two new rooms, newest first. A new room was created less than seven days ago. Then come all other rooms, also the remaining new rooms, most members first. An unknown member count is zero. Rooms with the same creation time or member count are ordered by name. Invited rooms can fill all five places. Each row shows the room icon, the name, a **New** dot for a new room, the description, the member count and **Join** or **Invited**, as in the room directory ([FDR-017](FDR-017-room-groups-and-sidebar-layout.md)). A row opens the room without joining it, so the member can see its join preview first. **Join** joins in place. A room joined from the panel keeps its place until the member leaves the Overview. If a **Leave** removes a row, focus moves to **Show all rooms**. The panel title counts all rooms to join, not only the five shown. **Show all rooms** opens the room directory at `/chat/{server}/rooms`. When nothing is left to join, the panel says so and keeps the link. The Overview has no room search, membership filter, **Join all** or **New room**: these are on the Rooms page. Joined rooms with unread messages are under **Happening now**, not here.
6. **Neighbors.** The Neighbors that the server advertises ([FDR-042](FDR-042-chatto-neighbors.md)). A card opens the server when it is already in the app. Otherwise it opens the Server Directory, which owns the join flow.

On wide screens, the welcome message and the rooms to join form the main column. The message of the day, the calls, and **Catch up** form a narrow side column. On narrow screens, the side column moves between the welcome message and the rooms to join. The page hides each section that has nothing to show, except the identity and the rooms to join. Without side-column content, the main column takes the full width. Members cannot hide the welcome message; a long message scrolls inside a limited height. Without a welcome message, the rooms to join start at the top of the main column, next to the side column. An administrator can hide the setup reminder for one server on the current device.

## Rationale

The Overview was only a room directory. New members land on it, so it is the best place to introduce the server and to show where activity is. All of its data is already in the server projection or in public server data. The page does not need a new API, so it works with every connectable server version.

The room directory has its own page. The Overview lists only rooms to discover, so it does not repeat **Happening now** or the sidebar. A short list keeps the welcome message and the activity visible on servers with many rooms.

Only two places go to new rooms before the member count decides. A new server member must see the large rooms, where most people are. On a server that often gets new rooms, a list with the newest rooms first would show only new rooms, often with few members. Two places still show that the server has new rooms. Invited rooms come first because another person waits for an answer.

The side column keeps short, current items next to the long welcome message and the rooms to join, so no row is left half empty. The welcome message stays visible because it is the server's own introduction, and a hidden one would have no way back; the height limit keeps a long message from pushing the rooms down. The setup reminder can be hidden because the same information stays available in the General settings. The device stores only a flag for each server, not the content (ADR-107). Members cannot hide the message of the day, because administrators use it for current information.

The Neighbors section reads the cached Neighborhood from the current server. The logos and banners are copies on that server, so the browser does not contact the Neighbors.

The band does not crop the banner. Administrators make banners at 1200×630, and a band of the full pane width is much wider than that ratio. A cropped banner loses most of its height and shows the remaining part enlarged and blurred. The band continues the edge colors of the banner, not a blurred copy of the full banner, so the center of the banner does not show through at the sides.

The page shows no online-member count. The API has no server-wide presence count, and a count from a universal room is not available on every server.

## Implementation

- `apps/frontend/src/routes/chat/[serverId]/overview/+page.svelte` composes the sections from `$lib/components/overview/`.
- `$lib/serverOverview` selects the missing profile fields and the catch-up rooms, and orders the rooms to join.
- `$lib/storage/overviewDismissals` stores the hidden cards per server.
- `ServerOverviewRooms` selects the rooms to join and keeps joined rooms in place. It shares `RoomDirectoryRow` with the room directory.
