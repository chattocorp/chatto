# ADR-049: Process-Wide Realtime Event Hub

**Date:** 2026-07-14

> **Amended 2026-11-28:** The mapper maps the viewer-independent part of a
> message post once for each envelope and shares it with all sessions that get
> the envelope. This shared value holds the decrypted body and the hydrated
> mention rows in process memory only, never in a projection, a snapshot, a
> log, NATS, or another store. It stays in memory until no session queue or
> connection refers to the envelope; session queue limits and the WebSocket
> write timeout bound this time for a slow session, and Go frees the memory at
> a later garbage collection without clearing it. After an edit, a retraction,
> or a key-shredding request, no viewer gets the shared body. The maintainer
> accepted this retention.

## Context

The realtime WebSocket receives durable facts from the `live.evt.>` EVT
republish and transient signals from `live.sync.>`. Each `StreamMyEvents`
connection previously created its own wildcard subscription to both roots.
NATS therefore copied every raw payload into every connection's queue, and
Chatto decoded it once per connection before deciding whether the event was
deliverable.

This multiplied global event traffic by the number of connected clients.
Private encrypted `message_body` facts were especially wasteful: their subject
already identified them as non-deliverable, but every connection retained and
decoded the payload before rejecting it. Each connection also maintained an
independent room-visibility cache and repeated identical projection waits and
RBAC-driven cache rebuilds for multiple sessions belonging to one user.

Realtime delivery is live-only. When a queue loses an event, the client must
reconnect and recover current state through projected reads; continuing a
healthy-looking but incomplete stream can leave authorization, room state, or
presence stale.

## Decision

Each Chatto process runs one `MyEventsHub` with one NATS Core subscription to
`live.>`, which receives both live roots. The hub processes incoming messages in order and performs shared
work before session fanout:

1. Classify the NATS subject before protobuf decoding. Discard private and
   non-deliverable EVT families, including `message_body`, immediately.
2. Decode each remaining event once.
3. For deliverable EVT facts, wait once for the local projections required by
   authorization and subsequent projected reads.
4. Apply room, asset, user, and transient-event authorization per connected
   user. Sessions for the same user share one room-visibility cache.
5. Fan the same immutable decoded event envelope out to that user's independent
   session queues.

For a new principal, the hub waits for the server content view to reach the
current EVT position. It then reads membership, room visibility and the exact
applied sequence together under the view’s read barrier. The wait is outside
the barrier so that the projector can advance. The hub holds no dispatcher
lock during either step. Ordinary messages, reactions and call facts cannot
force admission to start again.

Registration crosses a dispatcher-owned channel after the dispatcher drains
the ingress messages already received by the process. If the dispatcher
processed a visibility change during capture, registration retries. The hub
skips room events through the captured sequence, so a delayed join cannot
undo a later departure. This also skips ordinary room messages through that
sequence. The WebSocket handler plans replay after registration, so the
replay boundary covers those messages (ADR-091).

The dispatcher remains ordered. In particular, RBAC facts wait for the RBAC
projection and refresh every connected user's shared visibility state before a
later room event can be authorized. Membership facts mutate the shared state
before the next event is handled.

Session queues are bounded by both event count and the encoded bytes referenced
by that session. A session that exceeds either limit is disconnected without
blocking other sessions. A process-wide NATS ingress loss or projection-wait
failure disconnects all current sessions because the hub can no longer prove
that their live stream is continuous. A lost `live.sync` message can also be a
security control, such as session termination. The hub quarantines new
admission, removes the lossy subscription and its old backlog, and only then
opens a fresh ingress generation.

Ingress loss must occur only when the replica is overloaded, not during a
normal burst. One message post can publish one `live.sync` invalidation for
each room member. Thus the subscription uses the NATS client's pending queue,
bounded at 64 MiB, and its callback waits until the hub accepts each message.
Do not use `ChanSubscribe` for this ingress: NATS drops a message immediately
when that channel is full (issue #3828). Reconnecting connections rebuild
visibility from current projections and register in that new generation.
NATS transport reconnection is also an ingress-loss boundary, including a quick
move to another member of the same NATS cluster. In that case, the NATS client
restores the hub subscriptions while admission remains quarantined. The Chatto
replica does not open a fresh generation until JetStream is accessible and its
registered projections are current again. Process-wide KV watchers are replaced
and must complete fresh snapshots across the same recovery boundary.

Presence continues to use its separate process-wide KV watcher because it is
latest-value runtime state rather than EVT or transient live-sync input. A
presence subscriber whose queue overflows is now marked lagged and closed so
the WebSocket reconnect path clears stale presence and hydrates current values.

The public `chatto.realtime.v1` protocol, EVT subjects and payloads, and
projected-read recovery contract do not change. Mixed-version clients continue
to observe the same authorized event shapes and reconnect behavior.

## Consequences

Realtime NATS subscription count, raw payload copies, protobuf decoding, and
projection-readiness waits scale with Chatto processes instead of connected
clients. Large private message-body facts no longer enter per-session queues or
the protobuf decoder on the realtime path. Multiple tabs or devices for one
user reuse the same room-visibility state.

Decoded protobuf messages are shared as immutable pointers. Future mapping or
filtering code must not mutate an event after hub publication.

One projection wait can temporarily hold up delivery for every connection on
the process. This preserves event order and is acceptable because projectors
normally lead or closely follow EVT republish. The wait remains bounded; a
failure causes explicit reconnect/catch-up instead of silent loss.

The hub is process-local and does not coordinate replicas. Every replica still
receives the singleton EVT republish, waits for its own projections, and
authorizes its own connected users. No correctness property depends on a
single Chatto replica.
