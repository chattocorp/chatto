# Realtime in the Chatto client and the bundled frontend

This document records how `@chatto/client` and the bundled frontend use the
realtime protocol: the event bus, the projection, recovery, resource reads,
and the frontend state that depends on them. The server side of the protocol
is in [FDR-045](../../../docs/fdr/FDR-045-realtime-event-stream.md).

Each server has one [`EventBus`](../src/realtime/eventBus.ts).
The bus sends every update to the `ServerStateStore` reducer first. Then it sends
the same update to the listeners, in the order that they subscribed. The store
reports its privacy and authorization boundaries through
[Store boundary events](../src/server/storeEvents.ts).
The frontend's per-server UI state
([`serverUi`](../../../apps/frontend/src/lib/state/server/serverUi.ts)) and query
cache ([`cacheRegistry`](../../../apps/frontend/src/lib/query/cacheRegistry.ts))
clear their copies of server data at these events. A semantic
event, such as a typing or presence change, is the update's `event` field.
Components subscribe through `useProjectionEvent` or `useTypingEvent`. An error
in a listener is logged. It does not stop the other
listeners or the transport, and the update is not delivered again. A reducer
error closes the transport, and the client connects again, because the projection
is then not current. A reset still reaches every listener first.

The [moderation inbox](../src/api/messageReports.ts) reads private reports
through the ConnectRPC Moderation Service. Report events do not enter the
realtime stream. Each case groups reports by the version that the member
shared. Send the content version from the selected message when reporting.
If a version is unavailable, show its reports without content or files.
Download an attachment with one authorized server stream per file.
Use the case revision from the review when you submit a decision.
Refresh the case if another report arrived. Only an explicit
`ALLOWED` state enables a decision. The frontend refreshes the inbox after
a decision or rejection and every 30 seconds while the view is mounted.

`ServerStateStore.latestEventCursor` is the opaque cursor of the last realtime
event that carried one or the latest `caught_up` boundary. The store records
it before event listeners run or catch-up reads start. It is `undefined`
before the first such frame and after a projection reset. The resume cursor
advances separately, only after required reads succeed.
Read it when a snapshot request starts, including when a view opens after an
event. Pass it to `minimumCursorHeaders` so the serving replica waits for that
boundary. For example, the room group editor refreshes its layout even when
the event does not change the viewer's sidebar.

When this client deletes or changes a message, `ServerStateStore` updates every
loaded timeline of that room, including closed threads. It does this before the
realtime event arrives.

`ServerStateStore` owns retained `RoomMembersStore` instances for the session.
Each instance has a reactive owner that lasts until the server store is
disposed. Room navigation selects an existing store. Public join and leave
events update its membership. Canonical user reads update the shared profile
owner directly.
These updates also apply while the room is not mounted.
Each join event also starts a profile read at the event cursor, even if no room
store exists. A retained room records the new member ID and resolves its name
from the shared user store. It does not start a second profile read. Member-list
reads at that cursor use the same boundary when they load profiles. An unknown
typing user starts one shared profile read during a typing burst. Room and
thread labels can use that profile before member-list loading finishes.
Each server store keeps one presence map, `ServerStateStore.presence`, for the
whole server. The store writes it from presence events and user resources. While
the client polls an inactive server, presence is not kept current. It becomes
current at the full catch-up when the server becomes active. A partial user read
without a presence value does not change a known value. A complete replacement,
such as the snapshot, which never carries presence, removes all values until
catch-up reads the users again. Presence dots and the member list read this map.
Replay updates profiles. Live catch-up also refreshes presence for retained
members. A user read that this client starts does not replace a presence change
that arrived during the read. An event during offset pagination restarts the
membership read with the event's minimum cursor. Recovery resets and room access
loss clear retained membership. Universal-room eligibility changes require a new
authoritative read rather than client-side permission calculations.

[UserStore](../src/server/users.ts) stores
public profiles by server, connection scope, and user ID. Directory and timeline
hydration share reads in batches of at most 100 IDs. Realtime updates supersede
pending reads; per-user revisions fence list/detail responses. Deletion markers
prevent old responses from restoring a removed user. Reset rejects pending reads,
and disposal permanently fences the retired owner. Profile expiry timers have
the same lifetime. See [ADR-101](../../../docs/adr/ADR-101-shared-client-user-profiles.md).
Snapshot user lists contain only referenced users. The client merges them into
the shared store. During full recovery at `caught_up`, it requests cached user
IDs at that cursor. The catch-up of an inactive server's poll does not make
this request after a resumed stream. Replay carries every profile change, and
only presence becomes stale. When the server becomes active, the client
refreshes presence. A confirmed privilege-only resume reads only missing DM
profiles, as described above.
A host can enable the client option `loadUserDirectory`. Then each live
server store reads the complete user directory after a full catch-up, in pages
of 500 users, and publishes each page as a partial user resource. The load
does not delay catch-up, and the poll of an inactive server does not start
it. `userDirectory.status` reports `idle`, `loading`, `complete`, `skipped`
(more than 20,000 users on a server without `UserService.SyncUsers`), or
`failed`. A projection reset stops the load and
the next full catch-up starts it again. A resumed stream does not repeat it.
On-demand profile reads stay available. On a successful live resume, the client
starts `ListPresences` alongside other reads and waits for it before reporting
ready. If it succeeds, the client reads only missing profiles and accounts
that still need a deletion check. Replay handles profile changes.
If the read fails or the server does not support it, the client refreshes
presence from profile rows. It reads loaded members, DM participants and
the viewer, plus all cached profiles if the directory is incomplete.
Only an unsupported RPC stops future attempts. After a reset
that keeps the view, the load reads by ID each known user that it did not
return, and removes the accounts that this read omits. The bundled frontend
enables the option; a bot usually does not. See
[ADR-101](../../../docs/adr/ADR-101-shared-client-user-profiles.md).
Against a server that has `UserService.SyncUsers`, the load is a sync. The
store keeps the sync cursor with its users. The first load has no cursor and
lists every user. A later load, after a reset that keeps the view, sends
the cursor and gets only the users that changed, with the deleted accounts as
IDs. If the server does not accept the cursor, it lists every user and the
store checks the users that the listing did not return. A server without the
read gets the offset pages of `ListUsers`.
With the client option `userDirectoryStorage`, the store restores the users
and their cursor from the device after a start, and writes each sync response
with its cursor. A stored user does not replace a profile that memory has,
and carries no presence. The registry deletes the copy of a server at
sign-out and removal.
On initial load and after a gap, the presence read runs in the background.
The presence map then has every user who is not offline, and a user without
an entry is offline. A presence event during the read takes precedence. See
[ADR-130](../../../docs/adr/ADR-130-sync-the-user-directory-by-changes.md).
Only an omitted ID from this requested set confirms account removal. A reset
generation and per-user revisions fence late reads and changes during the check.
A room's first page and full background load remain separate so
mention completion can use names early and search while loading continues.
Room member state retains membership IDs and resolves profiles from the shared
owner. Complete DM projections pass their member IDs directly to room member
state. Search results retain IDs too. Pending profiles do not create empty member
rows; the rows appear when the shared owner receives those profiles. Deleted
accounts retain a deleted-user row through the shared owner's tombstone. Connected
rooms do not keep another profile copy. Typing labels prefer that owner when a
member row also has profile fields. The quick finder
reads that owner directly without starting profile requests. Server-scoped name
and avatar views read the same current profiles. The current-user bar also reads
custom status from this owner for its badge, menu actions, and initial editor
value. Its viewer snapshot is only a fallback when the profile is not loaded.
This lets status changes from another session update the bar without a viewer
reload.
Three independent presence-filtered scans publish connected members while the
full directory loads. Each status filter also supplies presence for cached
profiles to the server's presence map. Per-user change versions prevent these
previews from replacing newer realtime presence. The full scan owns completion
and final membership; failed
or late previews cannot block it or restore state after a reset.

The per-server store checks permission events before it changes retained role
assignments. Relevant changes refresh viewer, room, room-group, server-state,
notification, and active-call resources. Unknown viewer role membership also
uses this refresh. The existing projection and cursor remain usable. Unrelated
users' assignments and cosmetic role changes keep the current projection.

Snapshot queries retain their observers and current data while they cancel
older reads. TanStack invalidates the server's snapshot queries before it
refetches active queries, so dependent reads cannot reuse stale snapshots.
Queries that share a dependency also share its replacement request. Failed
permission checks remove cached data; inactive snapshots are discarded without
refetching them. Checks paused while offline hide their cached data and resume
when the client reconnects. Query invalidation also fences late matrix
mutations independently of component disposal. Room membership or message-read
changes clear the affected plaintext stores and fence their older reads.
A private permission change, role deletion or change to a local Shield Mode
selection can affect a single thread without changing any room permission.
The store clears retained message data before it checks access again.
Searches keep their input and refresh their results. Fresh route authorization
removes pages whose access was revoked. The shell and other pages remain mounted
and visible. Search and member checks run even when another resource read fails.
Role changes apply before asynchronous checks, so overlapping checks cannot
discard an earlier role change.
Authentication loss and `RESYNC_REQUIRED` still use full privacy cleanup.

An active local call stays connected while private data reloads. Fresh room
permissions then stop only revoked media, or disconnect the call if membership
or `call.join` access was removed. The server independently enforces LiveKit
participant permissions, including when the client cannot finish its reload.
New media actions remain disabled while their permission data is absent.
Catch-up always
loads the viewer's own member record so later role checks have current explicit
assignments, even when no visible room references that viewer.

Each connection has a private-data generation. The ConnectRPC interceptor
rejects older responses before API helpers can publish their data. Reset
handlers run independently; a failed required store cleanup prevents catch-up
from marking the projection ready. The server route hides private children
while the projection is unusable.

Role create/delete completion runs inside the request operation, outside the
route's mutation observer. The application layout owns page-visit tracking.
A reset does not end a visit, but navigation does, including leave and return
to the same URL. A successful obsolete mutation can navigate using submitted
IDs while its response data stays discarded. Connection or session replacement
also prevents old navigation. See ADR-062.

Notification creation hints carry `created_notification_id`, including during
Do Not Disturb and for initially read occurrences. Updates and removals omit it.
The frontend waits for the coalesced notification resource reads, then checks
the retained unread row and its attention level, local read views, Do Not Disturb status,
and per-server sound preferences. This wait adds no RPC and does not consume
cursor-owner failures.
Only newly created unread Important occurrences can trigger sound; Ambient
occurrences remain silent. It groups eligible concurrent creations into one
sound and remembers 256 IDs per server
subscription. Failed reads, missing rows, reset state, and disposed subscriptions
do not play a sound. Periodic reconciliation is silent. Web Push keeps its
server-side policy checks.

The app-icon badge uses Important unread attention across authenticated servers.
It is an unnumbered flag; the window title shows the Important count. Ambient
attention contributes to neither. Push payloads carry `attentionLevel` at the
root and in declarative notification data. The worker sets a flag only for
explicit `important` attention, then asks visible windows to reconcile current
state. Ambient, unknown, and legacy unclassified pushes do not set a badge.
Outgoing push payloads omit numeric app badge values.

The frontend keeps a RAM-only
[`ReadViewRegistry`](../../../apps/frontend/src/lib/state/server/readViews.ts)
for each server store.
Mounted thread panes register independently and remove their own registration
when they unmount. Exact room and thread targets permit concurrent views;
a room view does not cover its threads. App focus and visibility gate the shared
attention rule. Notification badges and sound use this rule without changing
server rows or counts. Presentation counts subtract only loaded unread
occurrences covered by a view. Each successful thread read also refreshes its
parent message and followed-thread queries. It refreshes notifications and room
state when the affected room has unread attention, the state is unknown, or an
outstanding read can replace it. These recovery reads use the existing refresh
scheduler without requiring a realtime invalidation.
This read does not replace the open thread's loaded message window.

The client reports the recovery kind, cursor and possible gap together when
catch-up succeeds. A fallback after an earlier catch-up or a delivered event
means that events can be missing. A reset does not clear this history.
`consumeEvents` and `run` report the gap with the next ready status.
`onSnapshot` reports projection resets, including a reset without a
snapshot frame. It does not signal that recovery has finished.

`createOnDemandClient()` requests protocol 4 `LIVE_ONLY` on every connection
and inactive poll. It sends its resume cursor when available. It keeps the
server profile, viewer and viewer roles current. The room directory (rooms
and groups), active calls, runtime settings and MOTD, custom emoji catalogue
and notifications each have a `retain()` method. The client reconciles retained
resources at the catch-up cursor. Changing demand does not reopen the socket.

On a confirmed `RESUMED` result, even with no events, the projection stays
in place. Otherwise, if no snapshot arrived, the transport resets the
projection at `caught_up` before it starts the reads. This also covers
account erasure on 0.6.x servers that cannot replay the deletion.
Cold recovery clears private data. Warm recovery keeps the view while it
checks permissions and reloads mounted timelines. The reset clears the old
resume cursor. If repair fails, the next connection repeats recovery.
The client processes later frames only after catch-up finishes.

Without directory demand, the client uses `BatchGetRooms` for open rooms
and threads. It checks them again after catch-up and permission changes.
An omitted room loses access. Directory release leaves these rows in the
projection until eviction and hides them from `roomList`. After a warm
fallback the client also refreshes retained files, pins and notices.
A failed initial access lookup retries when a caller uses the room again.
Profile reads follow cached users, active reads and loaded member lists.
The client records presence events even while a profile is loading.
A fallback rechecks cached accounts for deletions. The complete user directory remains opt-in.

For queued projection reads, the first retain and realtime hints share the refresh queue. A hint
during a read schedules another read. A failed read started by a consumer after connection sets the store
error. A failed catch-up or event read blocks the cursor and triggers a retry.
The last release invalidates outstanding results, including permission reads.
Emoji reads use the catalogue's own cancellation and retry logic. Servers
without that RPC report `unsupported`.

The bundled frontend uses `createOnDemandClient()` and selects `LIVE_ONLY`.
It retains the room directory, notifications, active calls, runtime settings
and custom emojis for the lifetime of each server store. It releases all
five when the store detaches.
A confirmed resume after a privileged mode change refreshes room access and
room groups in both clients. It skips unrelated active call and runtime
reads. The emoji catalogue still checks permissions. See
[FDR-046](../../../docs/fdr/FDR-046-privileged-mode.md).
During full catch-up, including ordinary resumes, the bundled frontend replaces the server
runtime configuration, viewer, visible rooms, room groups and notifications
with cursor-bounded ConnectRPC results. It refreshes presence separately.
Room groups include filtered sidebar entries and group permissions. Access
can change without a layout event, for example when an invitation expires.

The on-demand client reads the message of the day and active calls on first
load and after a gap. On live and poll resumes, replayed changes trigger
reads. A loaded announcement needs no other read. The client always reads
runtime configuration because it can change at restart. Both settings share
the `serverState` handle.

The client reuses an empty call list from a successful catch-up if the room
directory and runtime settings are still loaded, the LiveKit URL is unchanged
and the viewer has gained no member rooms. A local change to the list also
requires a new read. A populated list always gets a fresh read on ordinary
resume to update room and participant details.

It replaces mounted timelines only after a gap because durable replay already repairs timeline
changes. It saves the `caught_up` cursor only after this reconciliation and all
earlier event-triggered resource reads succeed.
Event and heartbeat cursors wait for pending reads without starting this
auxiliary refresh. Thus a replay runs one auxiliary refresh at `caught_up`,
not one refresh per event.
If recovery after a gap fails, the next connection starts without a cursor.

A warm replacement keeps the normal route visible. Fresh room permissions
remove access to affected rooms; cursor-bounded timeline reads replace retained
message windows when they complete. An interrupted replacement leaves the
prior view visible while the client retries the reads. The client
keeps each projection and its resume cursor in memory only. A page load starts
without a cursor and reads current data. See
[ADR-107](../../../docs/adr/ADR-107-keep-chat-data-out-of-device-storage.md).
The runtime coordinator starts realtime and notification sync when viewer
verification succeeds. Room and DM selectors keep retained data displayable
during recovery and retry. Actions stay gated by verified
authority. Verified origin authentication also starts browser-session renewal.
The chat root installs origin-session termination handling from the registry's
verified viewer, even when the route still has no loaded viewer. When the
origin rejects its viewer and no loaded data remains, the chat root starts
origin sign-in and keeps the current page as the return path.

`CurrentUserState` owns the complete account and one pending account request for
each server. Route loading and recovery use that owner. Transient retries are request policy, with no separate account cache. The
registry checks identity changes before it publishes the response. Account
reset, newer live viewer data, and store disposal reject older responses.
HTTP commands proceed independently of realtime catch-up. The composer
does not use WebSocket status to disable input or sending; request errors retain
the draft through the existing submission path.
Snapshot catch-up replaces retained rows through the normal timeline read;
member refreshes publish their complete replacement without a partial-page gap.
Settings wait for complete account data; the transport coordinator does not
populate or clear it. See
[ADR-101](../../../docs/adr/ADR-101-shared-client-user-profiles.md).

The projection stores canonical public resources. It does not store
realtime-specific resource copies. Resource invalidation events collect for
10 milliseconds before a ConnectRPC read starts. Adjacent events for the same
family share one read at the latest received cursor. Room-scoped hints batch
the named room IDs through `BatchGetRooms`. Partial results keep unrelated
rooms. Omitted IDs and archived rooms use the normal room-removal boundary.
Creation, universal membership, layout changes, permission checks, catch-up, and
invitation expiry still read the complete directory where needed. If another event reaches
the same resource family during a read, the frontend runs one follow-up read
at the newest event cursor. Both the collection delay and follow-up reads are
part of cursor reconciliation. Notification invalidations still require an
authoritative notification-list read because their events carry no replacement
notification data. Occurrence-change hints request that list. Permission,
layout, and universal-room changes request it too, because they can hide or show
stored notifications. Badge hints request room state, not notifications. A post requests room state if the room
is missing from the directory. For DMs and group conversations, the client
updates activity locally with `message.read`. With interaction-only access it
reads the affected room again at the event cursor to get the times for related
threads. The user-scoped post-commit hint reconciles the poster's
Slow Mode deadline and thread-follow changes. Posting does not write read
markers or notification read boundaries. The conversation pane uses its
normal arrival handler for every author, including the viewer, when the app
is present and the pane shows the latest message. Explicit room/thread reads
own the read-state writes and their invalidations.

A self-authored Badge hint can skip the room read when the room is already
read and Slow Mode is disabled. A room-read hint can also skip an already-read
room. These checks use raw server state, not the attention hidden by an active
view. Unknown state, failed reconciliation, and outstanding reads retain the
refresh. Other actors' Badge hints always refresh rooms because they can either
create or remove attention. Posting can clear older notification occurrences;
their occurrence-change hints still refresh the list. Reconnect reconciliation
is unchanged and repairs missed transient hints. No resources are added to
event payloads, and no new external system receives user data.
The message queue deduplicates pending IDs and serializes batches within each
room. An event that arrives during a read queues another read for its ID and
prevents the older result from being applied. Reset, room-access loss, and
disposal fence outstanding responses. Required author reads are also bounded
to 100 IDs. Both message and author failures prevent cursor advancement.
Remaining timeline-window reads retain each distinct pending anchor, direction,
and minimum cursor. One bounded page cannot replace a read for another anchor.
Identical pending window reads share one request. Cursor
advancement waits for active and queued reads, including reads that started
without a cursor. A failed refresh closes the socket without saving that event
cursor.

After account deletion, the frontend rejects that user's profile in later
user-resource responses before it updates local state or notifies other consumers.
This applies to profile refreshes, DM user reads, and catch-up user batches.
The deletion record stays in memory until the next reset of the
projection. Reads from an earlier reset generation cannot update the new projection.

The server does not close the connection for an account deletion. Thus the
client discards that user's content itself when it gets the deletion event.
Each loaded room and thread timeline makes the messages of that user
tombstones at once. It applies the same rule to rows of that user that arrive
later, so a read that started before the deletion cannot restore content.
Loaded file and pin lists are cleared, and an open panel loads again. Then the
client reads its loaded timelines again at the event cursor to get the
server's rows. The server can send the deletion event two times for one
account; the second event repeats the same steps.

The user page calls `StartDM` after navigation. Before it renders the
conversation, it uses
`ServerStateStore.ensureRoomAvailable` to refresh a missing room through the
same resource pipeline and wait for DM participant hydration. This prevents
the room view from treating a delayed creation event as an unavailable room.
Route cleanup suppresses late results. Store disposal and projection resets
invalidate pending reads. Empty DMs remain excluded from sidebar navigation.

The browser keeps one in-memory resource view and cursor for each
authenticated server. Only the active server keeps a persistent socket.
Inactive servers use bounded periodic catch-up sockets. An inactive server
without usable data gets a catch-up immediately. This includes a server that
became inactive before its first catch-up completed. Tab wake and network
recovery start a new catch-up for each inactive server at once. They discard a
catch-up that started before the wake and clear its failure status. A page
reload starts without a cursor and performs new resource reads.

The frontend keeps its resource view during access-token rotation, cookie-session
renewal, server switches, network reconnects, and tab wake. It replaces the
socket and sends the same cursor. The server closes the connection when a
credential expires, needs renewal, or is no longer valid. See
[FDR-023](../../../docs/fdr/FDR-023-authentication-and-sessions.md).

The browser resets its liveness timer on every server frame. A heartbeat can
carry a fresh cursor for the last durable sequence that this socket has
delivered. The client retains it only after earlier reconciliation succeeds. It replaces a
socket after a heartbeat stall. An undecodable or unknown top-level frame
causes a reconnect without cursor advancement.

If a required read fails during the first live reconnect, the client retries
immediately once. A read that started on the previous socket can cause this
failure. The retry uses the last safe cursor and still counts toward backoff.
If it fails again, the next ordinary retry waits 10 to 12.5 seconds.
Network failures and server-directed retries keep their usual delays.

## Bots and headless hosts

[`@chatto/client`](../README.md) consumes the realtime protocol for the
bundled frontend and for headless hosts. Bots connect with
`createClient().connect()` and a bearer API key. They use the same realtime
transport, projection, and recovery as the frontend, through the same `Server`
object. A bot client keeps every connected server live. A server handles
events in order, reports a gap when a later snapshot replaces the stream, and
supplies addressing recognition and process-local accepted-delivery tracking.
The [Botto example](../../../examples/botto/README.md) routes message events
into new or active Runling conversations. Runling itself has no Chatto runtime
dependency.

## Message reconciliation

An authorized message-post event carries `body_plaintext` for immediate
display. EVT does not store this field. The frontend inserts a temporary
timeline row from the event ID, actor, time, reply references, and plaintext
body. Values that belong only to the complete message resource start empty.
These values include attachments, link previews, reactions, pin state, thread
counts, thread participants, and the timeline cursor. The server-scoped
[`TimelineSync`](../src/server/timelineSync.ts) keeps the loaded timelines,
files, and pins current. Its
[`MessageReconciler`](../src/server/messageReconciler.ts) collects affected
message IDs for 10 milliseconds, then reads at most 100 IDs per room with
`BatchGetMessages`. It uses the latest received event cursor as the minimum
read boundary. Opaque cursor strings are never sorted.

Each result supplies the same authoritative message to room timelines, open
threads, Files, and pins. Loaded thread roots and echo rows join the same
batch. Related IDs first found in a response use a follow-up batch. Closed
threads do not need a mounted timeline for their files to update. Text-only
posts leave file rows unchanged. File and pin updates preserve loaded pages;
they do not restart the lists. Initial loads, pagination, system-event rows,
and snapshot recovery still use their collection APIs. Message updates do not
replace pagination cursors or imply that a gap in a loaded window is complete.
The Threads indicator checks the current viewer's follow state for each loaded
unread message notification in a thread. For roots outside the room timeline,
it batches message reads by room without fetching user profiles. It reads
an omitted root through the thread timeline because a deleted root can still
have visible replies. The transport handles network retries within a single
10-second deadline for each read. If a read fails, the next refresh checks
the root again. A viewer-state event supersedes a pending read. Unmounting
the indicator, resetting the store or losing room access cancels the affected
reads and retries. These checks do not advance a read cursor.

After a successful thread-read acknowledgement, the root message also uses
this queue. Acknowledgements that arrive during an active read can require a
follow-up batch; they do not refresh the timeline window.

The temporary row uses the connection-scoped user store to resolve its author.
If that store has no profile, the row keeps its body visible and shows a
neutral avatar and a name skeleton. A failed message read fails
reconciliation. An omitted message is removed or tombstoned through the
existing message-deletion rules. Neither case marks the account as deleted.
The shared response replaces a temporary row only if no newer row change
occurred during the read. Account deletion clears copied author data and the
loading state. Deletion fences also apply to late responses and cached-author
fallback.

Message command responses and shared message reads use the same user store as
room directories and the realtime projection. They fetch only missing users
and share concurrent reads for the same user. A profile-change event
invalidates that user's summary; account deletion, projection reset, and store
disposal fence pending cache loads. A missing result from a shared read at a
different cursor is retried at the caller's cursor. Each user request contains
at most 100 IDs.

Public asset processing and deletion events include the owning room and
message IDs. The server omits events without a message target. The frontend
uses these IDs to read each affected message once and update its loaded
timeline, file, and pin rows.

Echo post frames resolve body, mentions, and reply attribution from the
original reply after projection readiness. Canonical edit and reaction events
refresh loaded echo rows through their original-message links. No extra
durable echo edit is required.

## Recovery and timelines

Room and thread timelines are not unconditional bootstrap families. The
frontend reloads each mounted timeline after a gap at the catch-up boundary through
`RoomService` or `ThreadService`. A read caused by a later durable event uses
that event's cursor as its minimum boundary. Files and pins retain independent
paginated reads for their collection membership. Changes to their message
content use the shared message queue, whose completion is part of cursor
reconciliation. Search and other lazy data retain their own reads. Canonical
events update resources that the client already uses; they do not open lazy
collections.

The bundled frontend gives each cursor-bounded ConnectRPC call a 10-second
deadline. A timeout fails reconciliation and closes the socket without cursor
advance. A new resource reset also starts a new local projection generation.
Late bootstrap, user, resource, and timeline responses from an older
generation cannot change the newer projection.

The room family of a snapshot includes joined DMs that do not yet contain a
message. Only DM summaries report whether the DM has root-message history.
The bundled client retains an empty DM for routing but omits it from
navigation until it contains a root message.

DM and group conversation summaries give members the latest readable post
time, including replies, and the latest readable root post time. The server
uses the same thread and history limits as the timeline. A reply in a hidden
thread does not advance either time. The server omits these times for
nonmembers and when no post qualifies.

Room summaries include `memberCount` when the viewer belongs to the room
or can join it directly. The count excludes deleted accounts, even in DMs
that keep a placeholder for a deleted participant. A zero count means the
room is empty. Universal rooms and older servers omit the count. An invitation
alone does not give access to it.

For a private room without a name, only members receive up to 10 sorted
active member IDs. Room summaries expose these IDs as `memberUserIds`,
including in room group entries. If a realtime snapshot lacks a profile,
both entries omit that ID. The room list exposes the profiles as `members`.
Use `memberCount` for the total. It includes the viewer even when the
viewer's ID is outside the first 10.
For more than 10 members, `roomDisplayName` passes up to two other names and
the number of remaining people to `RoomLabels.membersAndOthers`. It excludes
the viewer from both. If the server omits the total or the client omits the
formatter, the label uses the available names.

## Pending room invitees

Call `store.rooms.pendingInvitees(roomId).retain()` while the member list is
open. Call the returned function on close. The
[invitee store](../src/room/pendingInvitees.ts) loads all pages and resolves
profiles through the shared user directory. Use `filtered(search)` to read
the matching profiles separately from room membership.

The store refreshes on participant invitation events, `pendingInviteesChanged`,
joins and departures. It uses the event cursor for each page and reconciles at
catch-up after reconnect. Reset fences earlier reads. Membership loss or room
deletion clears the list. The store removes expired rows on a timer and checks
again when the document becomes visible. Last release cancels the timer and
clears the rows. Older servers can return `UNIMPLEMENTED` and the list stays empty.

An invitation creation event or a room-only change also refreshes the loaded
room timeline with the event cursor, independently of the member list. The
room-only change loads the latest page because a response has no row. Only a
timeline read can supply the sender and recipient together. The client hides
the row if either profile is missing or deleted or membership activity is off.

## Permission changes

RBAC facts use normal public events in both live delivery and replay. Role
creation, metadata changes, and ordering changes refresh role data without a
full reload. Role catalogue, individual role, and role-member reads wait for
the committed RBAC boundary before the server reads its local projection. Thus
a follow-up read can use a different replica from the realtime connection.

Local assignment rosters are separate, paginated reads. Check
`ServerInfoState.supportsScopedRoleAssignments` before using
`createLocalRoleAPI` from `@chatto/client/api/localRoles`. Keep the exact
target with each row. Refresh after a change and discard stale pages on
authority loss. An unavailable local RPC must never trigger a server role
operation. Server badges use only server assignments.

A holder receives `viewer_permissions_changed` with `local_role_assigned`
or `local_role_revoked`. Neither includes an actor, role or target. Protocol 4
clients that ignore the nested change still refresh access. A room move or
permission change can also trigger a private refresh for a local holder or
their bot. Other viewers get no roster updates for local assignments. Read
the roster again when opening it or after an edit.

Server assignment and removal events name the user and role so member lists can
update. Role permission events name only the role; direct user permission
events go only to that viewer and contain no private decisions or scope IDs.
Bots also receive a viewer permission event for changes to their owner's
direct decisions or assignments. Role permission changes and deletion
conservatively notify bots because deleted roles no longer retain their former
owner assignments. Cosmetic changes do not reset bots.

The client checks effective authority when its own assignments, a retained
role's permissions, the `everyone` role, or its direct permissions change.
Cursor-bounded resource reads refresh authority in place for every viewer.
Active snapshot queries reauthorize their own scopes; inactive private
snapshots are discarded. The page remains visible and interactive during the
check. Denied or failed reads clear the affected resource, not the server
projection. Permission events do not clear the resume cursor or request a new
WebSocket snapshot.

## Browser push notification cleanup

[`PushNotificationSync`](../../../apps/frontend/src/lib/components/PushNotificationSync.svelte)
exists once per authenticated server account. It serializes checks after
notification-store revisions, focus, visibility, network recovery, and the
service worker's visible-app refresh message. Unmount and identity or revision
checks discard stale asynchronous results.

The browser adapter enumerates notifications across service-worker
registrations before a fresh server read. Optional `serverOrigin` and
`recipientId` push data scope each occurrence ID to its owner. The
notification store keeps at most 1,024 confirmed local read or delete IDs as a
memory-only fast path. Otherwise it reads the first server page: explicit read
rows can close, but absence proves handling only for a complete page or an
exact zero unread count. Optimistic state and reset placeholders cannot close
notifications. Unknown older rows remain displayed when the response is
partial. Checks with no matching browser notifications make no server request.
This path adds no persisted state or background control push.

## Custom emoji

Each server owns a [custom emoji catalogue](../src/server/customEmojis.ts).
An active catch-up starts a background scan if the catalogue is incomplete.
The scan uses one minimum cursor for all keyset pages. The store stages the
pages and drains changes that arrive during the scan before it publishes
the ID and name indexes together. Inactive polls do not start a scan.
A resumed stream can reuse a complete catalogue.

Live changes fetch up to 100 IDs per request at the latest event cursor.
The cursor waits for these reads. A missing ID or deletion prevents late
responses from restoring that ID. A change to a name can merge or split
reaction groups. The client reads affected loaded messages again at the
latest received cursor. An image replacement keeps the name and ID.

Permission changes reload action availability. Deleted creators lose their
link. A warm reset retains visible rows until the new scan completes.
Account reset and disposal abort reads and clear the catalogue. An older
server can return `UNIMPLEMENTED`. The client retries after a version change.
No image bytes or catalogue entries go into device storage.

## Message UI

Each server shares mounted views by room and original message ID. The client
batches up to 20 reads per room and releases each view on last unsubscribe.
Transient presence and view notices invalidate the relevant
view. A newer read supersedes all previous reads, including ones still in
flight. Refresh timeline presence and mounted views on each reconnect, even after cursor resume.
Reuse mounted or cached edits only when the read confirms the same nonempty
attachment instance ID. An out-of-order notice alone cannot invalidate edits.
A room access loss clears the affected views. For renewable sessions, a privacy reset discards the
subscriptions and queued private interactions and invalidates old handles. Fixed API keys keep the same account, so a reset reloads views and preserves queued clicks.

The ordered bot loop and direct listeners receive private interactions
through the existing realtime stream. These events have no replay cursor.
Keep their documents out of timelines, persistent storage and logs. See
[the client examples](../README.md#message-ui-genui) and
[ADR-139](../../../docs/adr/ADR-139-message-genui-latest-views.md).
