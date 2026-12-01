# ADR-130: Sync the User Directory by Changes and Keep a Device Copy

**Date:** 2026-12-01
**Status:** Accepted

## Context

The bundled client holds the complete user directory of the server in view
([ADR-101](ADR-101-shared-client-user-profiles.md)). With all users in the
client, the quick switcher finds each user without a request, and sends
nothing that the user types to a server (FDR-015).

The first version read the complete directory again in three situations:

- at each page load and each start of the app;
- when a tab was open but disconnected for more than 15 minutes, because the
  realtime resume cursor has that lifetime
  ([ADR-091](ADR-091-semantic-realtime-events-with-bounded-resume.md));
- never after a short reconnect, where replay brings the changes.

A complete read is approximately 80 bytes for each user after compression:
0.8 MB for 10,000 users. The cost grows with the server, and each client pays
it again and again, although few users change between two reads.

Replay does not carry presence. After a reconnect, the client knew the
current presence only of the users that it read again by ID. With the
complete directory in the client, that is a small part of the known users.

## Decision

### The server reports the users that changed

`UserService.SyncUsers` returns the users that changed after a sync cursor.
Without a cursor it returns every user. A client reads the complete directory
one time and then asks only for changes.

- A new projection records, for each user, the position in the event log of
  the last public change, and whether the account is deleted. It applies only
  the user facts that the realtime stream delivers to every connected user,
  and role assignment facts, because a directory row has the roles of the
  user. Thus a sync reveals nothing that realtime delivery does not reveal.
  The projection has no snapshot. It replays its facts at each start, so its
  positions are exact.
- A sync lists users in the order of their last change. A user that changes
  during a sync with more than one response moves to a later position and is
  listed again. No user is skipped. Offset pages do not have this property.
- A deleted account is listed with its ID only, when the request has a
  cursor. A complete listing has no deleted accounts.
- The cursor is a sealed token, as the other public cursors are. It is bound
  to the account, to the event log incarnation, and to its issue time. It is
  valid for 14 days. When a cursor is not usable, the server lists every user
  and sets `reset`. The client then removes each stored user that the listing
  did not return.
- Before it reads the rows, the server waits until the profile and role
  projections of the replica reached the position that the response cursor
  will have. Without this wait, a row could be older than the cursor, and the
  client would not get that change later.
- A replica that is behind the position of a request cursor waits for a
  short time and then answers `UNAVAILABLE`. The client tries again later.

`UserService.ListPresences` returns the effective presence of each user who
is not offline. The server holds this data in memory. The client calls it at
each full catch-up of a live server and treats each user that is not listed
as offline. A presence event that arrives during the read takes precedence.

### The client keeps the cursor in memory

The server store keeps the sync cursor with its users. A snapshot that keeps
the current view keeps the users and the cursor, so the load after it asks
only for changes. This removes the complete read after a long disconnection
of an open tab, without device storage. The store forgets the cursor when it
clears the users: at a reset that does not keep the view, at the end of a
session, and at disposal.

Against a server without `SyncUsers`, the client uses the offset pages of
`ListUsers`, as before. Against a server without `ListPresences`, presence
comes from user rows and events, as before.

### A host can keep a copy on the device

A host can give the client a `UserDirectoryStorage`. The bundled frontend
gives an IndexedDB storage. The copy has the public directory rows of one
server, as one account reads them, and the sync cursor that belongs to them.
After a start, the client puts the stored users into memory and asks the
server for the changes since the stored cursor.

This amends [ADR-107](ADR-107-keep-chat-data-out-of-device-storage.md), which
keeps profiles out of device storage. The costs that ADR-107 names are
answered as follows.

- **Private data on the device.** The copy has only rows that each signed-in
  user of the server can read. It has no presence, no messages, no member
  lists, no notification state, and no account data. The registry deletes the
  copy of a server when the account signs out, when a new sign-in is
  necessary, and when the server is removed. The copy of one account is
  deleted when a different account opens the same server. The cursor is bound
  to the account on the server, so a copy cannot be continued with a
  different account.
- **Writes during normal use.** The client writes only during a directory
  sync. A sync of changes writes one transaction for each response, with the
  rows and the cursor of that response. A complete listing writes one
  transaction at its end, which replaces the copy. The cursor of a part of a
  listing continues only that listing, so the client does not store it with a
  part of the users. Realtime changes are not written. The stored cursor is then
  older, and the next start gets those changes again from the server.
- **Display data without authority.** The client reads the copy only after
  the server verified the viewer and the realtime catch-up is complete. It is
  not a cold-start view. A stored user does not replace a profile that memory
  already has.
- **Stale tabs.** The client holds a Web Lock for the server from the read of
  the copy to the last write of that sync. A deletion of the copy waits for
  the same lock, so a sync in a different tab cannot write after it. Each start is one step: read the
  stored cursor, get the changes since that cursor, write them with the new
  cursor. Two tabs cannot mix their steps.

One cost stays. A stored user can be out of date until the sync after a
start ends. In particular, the name of a deleted account stays on a device
until that browser syncs again or the account signs out. After 14 days the
cursor is not usable, and the next sync replaces the complete copy.

The resume cursor, timelines, member lists, and all other chat data stay in
memory only, as ADR-107 decides.

## Consequences

- A start with a device copy, and a long disconnection of an open tab, read
  only the changed users. A start without a copy reads the complete
  directory one time.
- Presence is current for every user after each full catch-up, also for the
  users that the client does not read again.
- The client has two load paths: the sync read, and the offset pages for
  older servers. The offset path can go when no supported server lacks
  `SyncUsers`.
- A server start replays the facts of the event stream for the new
  projection, with one filter for the complete stream. The projection drops
  the facts that it does not use before it decodes them, and it does not
  decrypt. On a server with 10,000 users, this replay took the same time as
  the replay of the user authentication projection. The replay time
  increases with the number of facts in the stream, as it does for the other
  projections that read the complete stream.
- A sync has no limit for the number of users. The limit of 20,000 users
  (ADR-101) stays only for the offset pages of a server without `SyncUsers`.
  The first load, the restore of the device copy, and the memory of the
  client increase with the number of users. These costs are not measured
  above 10,000 users.
- A deployment that must not keep public profiles on shared devices can give
  the client no storage. The sync by changes in memory then still applies.
