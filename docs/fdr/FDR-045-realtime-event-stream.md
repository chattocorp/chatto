# FDR-045: Realtime Event Stream

**Status:** Experimental
**Last reviewed:** 2026-11-28

## Overview

The realtime event stream gives authenticated clients an authorized live view
of one Chatto server. Bots, integrations, alternate clients, and the bundled
frontend use the same semantic event contract. The bundled frontend also uses
the stream to build and maintain its local server projection.

## Behavior

- New message bodies appear while author details load. If the author is not
  cached, the client shows a neutral avatar and a name skeleton. A failed
  lookup shows “Unknown user”. Account deletion keeps the deleted-user label,
  including when the account is deleted during the lookup. People and bots
  use the same behaviour. Timeline pages also leave a missing author profile
  unresolved. The message row updates when the shared user store receives the
  profile. Only an explicit deletion reference shows the deleted-user label.
  A timeline reference does not mark an account as deleted in the shared user
  store. A realtime deletion event or a cursor-bounded check of requested
  cached user IDs confirms deletion. A partial snapshot user list cannot
  confirm deletion by omission.

- A client opens one authenticated realtime subscription for a server.
- A subscription selects `SNAPSHOT` or `LIVE_ONLY` initial state. Snapshot
  clients receive current canonical resources through the WebSocket when
  resume is not possible. Live-only clients start at a stated current boundary
  without historical events.
- The stream sends authorized public events for messages, edits, retractions,
  reactions, membership, rooms, profiles, calls, and other public activity.
- Message, asset, and typing events go only to room members. The viewer also
  needs `message.read`, or `message.read-interactions` and a relationship to
  the canonical thread root. This rule applies to channels and DMs. Before
  delivery, the server waits for the Threads projection, so that a post can
  establish its relationship before the server authorizes it.
- Live delivery and replay send the viewer's own leave, removal, or suspension
  fact after membership ends. This closing fact lets the client remove the room
  state that it retained.
- Public events contain the canonical event ID, source time, visible actor ID,
  a dedicated public payload message, and an optional opaque resume cursor.
  These are sibling fields in the public event shape.
- The server omits internal events. Storage-only fields do not exist in the
  public payload schema. Authorized `_plaintext` fields exist only in public
  payloads. The server never sends raw EVT bytes.
- A client can ignore an event type that it does not use and still retain the
  event cursor.
- Typing, presence transitions, notification occurrence signals, read-state
  signals, and other cursorless activity are live-only. ConnectRPC supplies
  current state when clients need it.
- A recently disconnected client can reconnect with its last safe cursor. The
  server sends authorized replayable events after that cursor before it
  continues live.
- A missing, invalid, expired, unsafe, or expensive cursor uses the requested
  safe fallback. It does not cause partial or unlimited historical playback.
- The recovery result explicitly distinguishes successful resume, replacement
  snapshot, and live-only fallback, including a successful replay with no events.
- A live durable content fact that has no safe public event projection closes
  the current projection stream. Snapshot clients reconnect and receive exact
  current state instead of relying on a cross-replica transient read.
- Resume, snapshots, and cursor-bounded resource reads use the caller's current
  authorization. Deleted, retracted, or erased data does not return in its old
  form.
- A client must tolerate duplicate events and use the stable event ID for
  deduplication.
- A client must discard an incomplete snapshot. A new snapshot also starts a
  new local projection generation. Late reads from an earlier generation must
  not replace newer state.
- The bundled client keeps the same viewer's room and timeline mounted while
  it refreshes data after a gap. It updates the view in place after fresh
  resources arrive. Reconnect changes the layout only when the displayed data
  changes. A changed or rejected viewer clears the private view.
- The client keeps its projection and resume cursor in memory only. A page
  load starts without a cursor and reads fresh state. See
  [ADR-107](../adr/ADR-107-keep-chat-data-out-of-device-storage.md).
- Public user profiles remain separate from the verified account. Account
  settings wait for complete live account data before they initialise drafts;
  later refreshes preserve edits. See [ADR-101](../adr/ADR-101-shared-client-user-profiles.md).
- The stream does not guarantee every intermediate transition after a client
  is offline beyond the bounded resume window.
- ConnectRPC remains the normal API for commands, explicit resource reads,
  pagination, history, and read-your-writes responses.

## Design Decisions

### 1. One public semantic event catalogue serves all clients

**Decision:** Durable EVT facts use `chatto.core.evt.v1.Event`. NATS Core
pubsub uses `chatto.core.pubsub.v1.PubSubEvent`. Realtime uses the explicit
`chatto.realtime.v1.RealtimeEvent.event` union and dedicated payloads in
`chatto/realtime/v1/events.proto`. Public names and compact field numbers do
not expose which internal source produced an event. Each payload has an
independent public layout relative to EVT. Client-facing pubsub variants reuse
the public payload type because they exist only for authorized client delivery.
The restricted private pubsub union still controls which variants can use the
cursorless path. Chatto does not provide a frontend-only mutation feed. Session
termination is a close frame, not an event.
**Why:** A message edit, reaction, or membership change has one public meaning.
One contract makes the API easier to learn and prevents client-specific event
models from disagreeing. The public union and payload file make all exposure
visible in the schema. Exhaustive descriptor tests keep the public catalogue
and explicit mapper aligned. See ADR-093 and ADR-094.
**Tradeoff:** A new client-visible event needs a public payload declaration,
union member, mapper coverage, reducer handling, generated clients, and
documentation. Durable events also need explicit field mapping. A pubsub event
needs a restricted private union member, but not a duplicate payload. This
design keeps storage fields out of the public type system and removes field
decorators from the EVT schema. Viewer-specific field policy is not part of
this version. Event authorization must make every delivered field safe. A
future narrower field needs an explicit viewer-aware mapping rule or a separate
authorized shape.

### 2. Initial state is explicit

**Decision:** A subscription selects `SNAPSHOT` or `LIVE_ONLY`. The bundled
frontend selects `LIVE_ONLY` and reads current resources at the catch-up
boundary. An event-only bot can use the same subscription without requesting
the room list. Snapshot clients still receive one authorized snapshot.
**Why:** The frontend already refreshes its resources during catch-up. It
can use the same reads on the first connection and after a gap.
**Tradeoff:** The frontend avoids duplicate snapshot data but depends on
several requests. If a required read fails, the client retries recovery.

### 3. Resume repairs recent connection gaps

**Decision:** Resume cursors provide bounded session recovery. An unusable or
expensive cursor selects the subscription's requested safe fallback.
**Why:** Short replay prevents visible state jumps during ordinary network and
credential reconnects. Strict bounds protect the server and keep realtime
separate from event-log export.
**Tradeoff:** A long-offline snapshot client can recover current state but can
miss intermediate transitions. A live-only client must fetch any required
current state through ConnectRPC.

### 4. Both initial states use the same event boundary

**Decision:** The WebSocket replica registers for live delivery and captures
EVT boundary `E`. On fallback, only snapshot clients receive an atomic
`snapshot` frame at `E`. Both modes receive `caught_up(E)`. Buffered durable
events after `E` follow in order.
The snapshot reuses canonical `chatto.api.v1` resource messages.

The snapshot contains the public server profile, complete visible room
directory, complete visible room-group layout, complete visible active-call
state, the viewer's directory member resource, and users referenced by snapshot
resources. It does not contain the complete user directory, timelines, search
results, files, pins, notifications, presence, read markers, or account-security
state.

**Why:** The same replica owns the snapshot and event handoff. This removes the
cross-replica bootstrap race and the client-driven second catch-up interval.
Reused resource messages prevent a second state schema.
**Tradeoff:** Snapshot framing is part of the WebSocket protocol. State that is
not in the bounded content view still needs explicit ConnectRPC reads.

After an event, a targeted ConnectRPC read can use that event cursor as its
minimum boundary. Each serving replica validates the cursor and waits until
its content view includes that boundary. It does not wait for unrelated
projections or later events. The server limits the wait to 10 seconds. This is
a minimum content boundary, not a historical read or an asynchronous-effect
guarantee. Clients must give these reads finite deadlines and must not retain the event cursor until required reconciliation
succeeds.

When a reconnect overlaps unfinished resource reads, the current connection
owns their failure handling. Work from a replaced connection must not consume
an error that the current connection needs to stop cursor advancement. A failed
read keeps the last complete cursor so the next connection can replay the change.

During full catch-up, the bundled frontend reads notifications and other
latest-value state. After a gap, it also reloads only mounted room
or thread timelines. Unmounted timelines remain lazy. A projection reset
invalidates any late response from an earlier projection generation.

### 5. Cursor-bearing and cursorless activity have different recovery

**Decision:** Public events with cursors can resume from EVT. Cursorless
activity is live-only. During full catch-up, the bundled client reconciles
the current server runtime state, viewer, rooms and notifications
through cursor-bounded resource reads. On resume, it refreshes presence
from the list of users who are not offline. If the list is unavailable, it reads
presence from user profiles. Replay covers changes to the message of the day
and voice calls. The app can reuse an empty call list if room access and
voice configuration still permit it. Room groups require the same validation as rooms
because permissions and visibility can change without a layout event.
It replaces mounted timelines only after a gap. Durable replay already
repairs their changes.
**Why:** Typing and presence transitions have no useful historical meaning.
Durable domain changes need ordering and short-gap recovery.
**Tradeoff:** A reconnect does not recreate cursorless presentation effects.
The bundled client does bounded reconciliation work after every catch-up, even
when durable resume succeeded.

#### Reuse after a quiet resume

The on-demand client can reuse a complete set of tagged responses when
the server confirms that they are still current. Every retained page must
have the matching tag. A different session, elevated authority, a server
restart, an incomplete load or a missed replay requires normal reads.
If requests go to different replicas, the tags differ. This optimization
works best when one server handles the requests.

| Read                        | What can change its result                                                                                                                                |
| --------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GetServerProfile            | Name, description, welcome message and branding changes, version and public address                                                                       |
| GetRuntimeConfig            | Push and voice configuration, upload and video settings, edit limits and deployment changes                                                               |
| GetViewer                   | Profile, preferences, private account facts, grants, configured owners, read boundaries, unread rooms and threads, username cooldown and privilege expiry |
| ListRooms                   | Directory and message activity, membership, visibility, grants, read boundaries, badges, timed bans, invitations and slow mode                            |
| ListRoomGroups              | Layout, links, group permissions and all nested room state                                                                                                |
| ListNotificationOccurrences | Recipient signals, reads, dismissals, expiry, actor and message changes, access, counts and pagination                                                    |
| ListPresences               | Effective presence changes with activity and time. Always refresh it separately on live directory resumes.                                                |

The server checks for changes since the original reads, including changes
whose live signal was lost. A lit unread badge can expire without a write.
The server withholds a tag when that deadline is unknown, or when a timed
change could invalidate a response. A resume with no visible events can
therefore still need new reads. The checkpoint expires within 12 hours.
A heartbeat never extends it. This lifetime stays below the 24 hours that
the store retains deletion markers. The server allows up to 250 ms for
validation during catch-up. If a source is unavailable it declines reuse.

### 6. ConnectRPC remains the explicit resource API

**Decision:** Realtime events carry enough authorized identity and context to
describe a change. Clients use ConnectRPC when they need an explicit resource,
large collection, history page, command response, or additional detail.
An authorized message-post event can include its client-only plaintext body so
the client can show the post before it reads the complete message resource.
The bundled frontend first creates a temporary row with the event metadata,
reply references, actor, and plaintext. It leaves resource-only values empty,
then replaces the row after `GetMessage` returns attachments, previews,
reactions, pin state, thread details, and the timeline cursor.
Room-layout changes use one refresh hint without hidden room references.
Asset processing and deletion events identify the affected room and message,
including when a processed derivative is deleted. Clients can refresh that
room without reading unrelated rooms. A posted
message states its room kind, thread root, and structured mentions so a bot
can choose whether to react without reading the room directory.
Role and broadcast mentions occur once per target, not once per recipient.
Each target states whether it included the caller when the message was posted.
Replay preserves this decision without using current membership or presence.
**Why:** Events should not become unbounded resource dumps. Complete public
resource APIs also let simple bots avoid maintaining the complete frontend
projection.
**Tradeoff:** Some integrations make a follow-up read after an event. Public
APIs need bounded batch reads when events commonly reference many resources.

### 7. Reliable long-offline automation is a separate feature

**Decision:** The realtime stream does not claim durable delivery beyond its
resume window. A future acknowledged webhook or paged activity feature can
provide that guarantee and reuse the public event vocabulary.
**Why:** Durable automation needs acknowledgement, retry, retention, and
operator-visible failure semantics. A browser-style WebSocket does not provide
those semantics safely.
**Tradeoff:** The first semantic realtime version does not satisfy integrations
that must process every transition after a long outage.

### 8. Startup uses one client message and five server frame types

**Decision:** The client sends one `RealtimeSubscribe` message. It sends no
more application messages on that socket. The server can send `snapshot`,
`event`, `caught_up`, `heartbeat`, and `close`. A `close` frame reports all
terminal protocol and session results. WebSocket control frames provide
transport ping and pong behavior.
**Why:** The former hello, subscribed, error, and application pong frames did
not change the subscription result. The existing completion frame reports
whether the server selected snapshot, replay, or live-only startup. An empty
replay must not look like a fallback that omitted past events.
**Tradeoff:** Protocol capabilities that must be known before subscribe need
discovery metadata or a new behavioral protocol version.

## Related

- **ADRs:** ADR-012 (two-tier realtime events), ADR-026 (event identity),
  ADR-033 (event-sourced state), ADR-034 (single event stream), ADR-042
  (protobuf-first public API), ADR-045 (public API stability), ADR-049
  (process-wide realtime event hub), ADR-091 (semantic realtime events),
  ADR-093 (public realtime event union), ADR-094 (separate durable and pubsub
  event envelopes), [ADR-107](../adr/ADR-107-keep-chat-data-out-of-device-storage.md)
  (no chat data in device storage)
- **FDRs:** FDR-004 (Message Editing & Deletion), FDR-005 (Reactions), FDR-010
  (Typing Indicators), FDR-011 (User Presence), FDR-012 (Notifications),
  FDR-016 (Voice Calls), FDR-019 (Room Lifecycle), FDR-022 (User Profile),
  FDR-031 (Client–Server Compatibility Discovery), FDR-038 (Bot Accounts)

## Open Questions

- Define whether reliable long-offline automation first uses outgoing
  webhooks or a paged public activity API.
- Validate the 15-minute cursor lifetime, 10,000-position scan cap, 2,000-event
  delivery cap, and 30-second catch-up limit against production measurements.
  Add a byte cap if event-size measurements show that event count is not a
  sufficient transport bound.
