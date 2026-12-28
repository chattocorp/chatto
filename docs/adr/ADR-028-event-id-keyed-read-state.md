# ADR-028: Event-ID-Keyed Read State

**Date:** 2026-05-06

**Updated:** 2026-12-16

**Status:** Partially superseded

**Partially superseded by:** [ADR-076](ADR-076-deterministic-notification-occurrences.md)
for user-visible Badge attention. Event-ID-keyed room and thread cursors remain
current.

**Tracking issue:** [#330](https://github.com/chattocorp/chatto/issues/330)

**Related:** [ADR-026](ADR-026-event-identity-via-nanoid.md), [ADR-027](ADR-027-instance-space-server-consolidation.md), [ADR-029](ADR-029-instance-to-server-rename.md), [ADR-030](ADR-030-space-tier-retirement.md), [ADR-076](ADR-076-deterministic-notification-occurrences.md)

**Naming note:** This ADR was written during the consolidation work and refers to subjects like `space.{s}.room.{r}.msg.*` and the legacy `SPACE_{id}_RUNTIME` KV bucket. Post-ADR-029/030, the subject became `server.room.{kind}.{roomId}.msg.*`; post-#596 read markers live in `RUNTIME_STATE` as `read.room.{userId}.{roomId}`. The core event-ID keying decision is unchanged.

## Context

Each user's per-room read marker (`room_read_status.{userId}.{roomId}` in the per-space RUNTIME KV) used to be the absolute JetStream sequence number of the last-read root message, encoded as 8 BigEndian bytes. `HasUnread` compared that stored seq to the room's current last-root seq.

ADR-026 already removed JetStream sequences from the public API and the event model — clients see only event IDs and timestamps. But the _persisted_ read-state value remained sequence-keyed, which becomes a problem for the ADR-027 ("Server consolidation") migration: Phase 4 of #330 will copy / renumber JetStream streams. After renumbering, every stored uint64 sequence is either silently wrong (it now points to a different message) or out of range. We want Phase 4 to be a clean stream copy with no read-state translation logic in the migration script.

## Decision

Persist the **stable event ID** (14-char NanoID, see ADR-022/ADR-026) as the read marker instead of the volatile JetStream sequence number. Use a **new key prefix** (`room_read_event.*` instead of `room_read_status.*`) so the legacy 8-byte uint64 entries are simply orphaned, not translated.

**Current use of the cursor:** Room and thread read operations advance the
stable event-ID marker. Timestamp responses resolve the event from the room
timeline projection, not from a subject-specific JetStream lookup.

ADR-076 separated user-visible Badge attention from this navigation cursor.
`HasUnread` now reads projected notification-occurrence Badge state and does
not compare the cursor with the latest room event. Marking a room or thread as
read still advances its cursor and durably covers matching notification
occurrences through the read-boundary handshake below.

### Explicit room and server reads

**Mark as read** advances one shared marker for the user. For a room,
store the ID of its latest ordinary post, including thread replies. For
the server, store the ID of the latest post across all rooms and threads.
A server read takes one RPC and does not enumerate rooms. Normal reads
advance only the individual room or thread marker. All markers use the
existing read index and stable event IDs.

Use the later of the shared room and server positions as the shared
position. Keep the revision of the exact key for conditional writes.
A server position can point to a private message. Never return that
position to the caller. Send one server-wide read event to the user's
sessions without a room ID, message ID or timestamp.

For each timeline, use the later of its individual position and the
last applicable post at or before the shared position. Compare positions
in stream order. For the room, select a visible root or channel echo.
For a thread, select a post in that thread after checking access to its
root. The shared position also covers replies that become accessible
later. It grants no access. The room read event tells clients when to
refresh thread state.

Each explicit read advances one notification boundary for the same scope
as the shared marker. The room boundary covers its timeline and all its
threads. The server boundary covers all rooms and threads. Automatic reads
advance only the boundary of the individual timeline.

Use the latest applicable boundary for unread dots, new notifications and
repair. If a wider boundary already covers the message, skip the narrower
write. Still check for unread occurrences so that a retry can finish an
interrupted read. Each covered occurrence retains its own read fact.

### Lazy "caught up at first read post-deploy"

Members always have a marker — `JoinRoom` and the DM `joinDMRoom` write either the room's current last event ID (room had messages) or an empty-string sentinel (room was empty). The empty string is a real value that means "member with nothing specific read yet"; `HasUnread` treats it as unread once any messages exist, so a brand-new member of an empty room correctly sees later posts as unread.

A _missing_ `room_read_event` key, by contrast, only happens for users who were members **before this PR shipped**. On their first `GetLastReadEventID` call post-deploy, the marker is lazy-initialized to the room's current last event ID and persisted, so they're treated as caught up. The legacy `room_read_status` key is never consulted.

The honest semantic is "caught up at first read post-deploy", not strictly "at deploy time": if a deploy-era user's first post-deploy interaction with a room comes after new messages have arrived, those messages are silently swallowed into the lazy-init. For active users this window is small (next page load); for inactive users it's the price of avoiding a per-instance migration step. We accept that trade given Chatto's alpha posture and the fact that read state is the most disposable data class in a chat app.

A related consequence: on a deploy-era user's _first_ `markRoomAsRead` call, the API response's `previousLastReadAt` is null (because lazy-init makes the previous and new markers identical). The frontend's "messages since last read" highlight window is therefore empty for that one call. From the next mark-read onwards it works normally.

Concurrency safety: lazy-init uses `bucket.Create` (atomic insert), not `Put`. If another writer (`MarkRoomAsRead`, `JoinRoom`, `PostMessage` auto-mark) wrote a real marker between our not-found read and our write, `Create` returns `ErrKeyExists` and we re-read instead of clobbering. This follows the project convention spelled out in `cli/AGENTS.md`.

### Process-wide read index

Room and thread markers remain authoritative in `RUNTIME_STATE`, but normal
reads come from a process-local index owned by `ReadStateModel`. One filtered
KV watcher per Chatto process receives the initial latest value for every
`read.room.>` and `read.thread.>` key, signals readiness after that finite
snapshot, and then applies local and remote updates.

Writes retain KV `Create`/revision `Update` OCC. A successful write waits until
the watcher has applied the returned revision before returning, which preserves
local read-your-writes without treating process memory as a distributed lock.
OCC conflicts wait for the conflicting revision to reach the index before
retrying. Membership and DM initialization use create-only writes so delayed
initialization cannot replace a newer user-facing marker. No watcher belongs to
an API request or WebSocket connection.

### Notification read-boundary handshake

Room and thread reads also cover matching notification occurrences. Because the
read marker lives in `RUNTIME_STATE` while notification lifecycle facts live in
the separate bounded `NOTIFICATIONS` event stream, the write first persists a
bounded notification read boundary in `RUNTIME_STATE`, then appends the covered
`NotificationRead` facts. A process-wide watcher gates startup and local
read-your-writes for these boundaries. Background repair replays unfinished
boundaries, so a crash between the two writes cannot leave covered occurrences
permanently unread. See ADR-076.

## Consequences

- **Phase 4 of #330 doesn't have to translate read state.** Event IDs are stream-renumber-proof; the bulk stream copy doesn't touch the read-state bucket. Legacy `room_read_status.*` entries can be deleted at any time (or never — they're tiny). Caveat: if Phase 4 ends up dropping and recreating the per-space RUNTIME KV bucket (rather than just renumbering the stream), all `room_read_event.*` markers go with it and every user becomes a deploy-era user under the lazy-init semantics above. That's likely tolerable but worth noting in the Phase 4 plan.
- **Read-marker lookup no longer performs a KV request per room/thread.**
  Cursor reads use the process-wide marker index. Startup cost and memory are
  proportional to the number of persisted markers, while steady-state cursor
  reads are process-local. `HasUnread` uses the separate notification
  occurrence model.
- **`GetSequenceTimestamp` is gone.** It only existed to resolve the old
  sequence markers for the mark-read response. `GetEventTimestamp` now resolves
  an event ID from the room timeline projection. `GetEventSequence` remains for
  the separate task of deriving a JetStream consumer start position.
- **`JoinRoom` / `joinDMRoom` always write a marker**, even for empty rooms. The empty-string sentinel is what lets `GetLastReadEventID` distinguish "fresh member, nothing read" from "deploy-era user, no marker at all".
- **Auto-mark on `PostMessage` for thread replies looks up the room's last root event** (one extra subject lookup per thread-reply auto-mark) so the marker always points to a real root event ID. Previously this worked by accident because seqs are linear across root and thread events; with event IDs, we have to be explicit. Whether thread replies should dismiss room-level unread _at all_ is a separate question for a future ADR.
- **Lazy init can silently swallow messages that arrived between deploy and a user's first post-deploy read.** Documented above; accepted.
- **API contract is unchanged.** `MarkRoomAsReadResponse` still returns `lastReadAt` and `previousLastReadAt` times — the same shape the frontend already consumed under ADR-026.
- **Room and thread reads cross a bounded log boundary.** The durable
  read-boundary handshake makes notification reconciliation retryable without
  moving read cursors or notification work into permanent domain history.
