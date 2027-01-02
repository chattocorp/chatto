---
title: How changes arrive live
summary: How a committed change reaches each connected app through one WebSocket, with a permission check for each event.
icon: icon-[lucide--radio]
---

The app talks to the server in two ways. It sends requests through the public API. It receives changes through one WebSocket, which is a network connection that stays open so that the server can send data at any time.

When Chatto commits a fact, such as a new message, each server process gets a copy of it. The process waits until its own state includes the fact. Then, for each live connection, it checks that the user is permitted to see the event, and sends a public event.

## Two transports, one contract

Protobuf files define the public API (ADR-042). Protobuf is a compact binary format with a schema. The app sends requests with ConnectRPC, a protocol that calls protobuf-defined services over HTTP. Reads, commands, and admin operations use it.

Method names follow one vocabulary, such as `List`, `Get`, `Create`, and `Update` (ADR-044). The bundled web app and a bot use the same API.

Live delivery uses a WebSocket with binary protobuf frames. Chatto does not use ConnectRPC streaming for it. A long-lived stream needs control of resume, heartbeat, reconnect, and backpressure (ADR-042).

A browser sends its session cookie with the HTTP request that opens the WebSocket, so the server knows the user before the connection starts (ADR-017). A bot puts a bearer token in its subscription message. For a cookie or bearer credential, the server checks it again once each minute.

## Two feeds inside the server

Chatto contains NATS, a messaging system. A message in NATS has a subject, which is its address. JetStream is the storage layer of NATS. It keeps the log of facts in the `EVT` stream.

JetStream publishes each committed fact again on a subject below `live.evt.>`. The `>` is a wildcard for all subjects below that root. Only the server reads this feed.

Some activity is not a fact. A typing indicator is useful only at that moment, so Chatto does not store it (FDR-010). The server publishes such signals on `live.sync.>` with plain NATS, and they are lost if nobody listens (ADR-012).

The two feeds use two different message types: `Event` for stored facts and `PubSubEvent` for transient signals. Thus a transient signal cannot go into `EVT` through the normal publisher (ADR-094).

## One hub, and one check for each user

Each server process has one hub with one NATS subscription to `live.>`, which covers the two feeds (ADR-049). The hub does the shared work one time, not one time for each connection:

1. It reads the subject and discards private facts, such as encrypted message bodies, before it decodes them.
2. It decodes each remaining event one time.
3. For a stored fact, it waits one time until the local projections have applied the fact.
4. It authorizes the event for each connected user.
5. It puts the same decoded event in the queue of each session of that user.

When the hub first builds a session’s room list, it reads membership and visibility at the same position in `EVT`. It ignores earlier room events that arrive late. For example, a delayed join cannot put a user back into a room they left. The server plans replay after it registers the session, so a client that resumes can still get messages up to that position (ADR-049, ADR-091).

Each session queue has a limit for the number of events and for their size. The hub disconnects a session that exceeds a limit, and the other sessions continue (ADR-049).

The wait in step 3 is necessary because authorization reads the projections. A new member must be in the membership state before the server decides who gets the first message.

Message, asset, and typing events go only to room members who also have the permission to read messages (FDR-045). Assume that Ana posts in a room. Ben is a member with `message.read`, so his app gets the event. Cleo is not a member, so her connection gets nothing.

The server uses the permissions that the user has at delivery time. This rule applies to live delivery, to replay after a reconnect, and to snapshots (ADR-091). Access that a user had earlier gives no access now.

## The public event union

The app never gets the stored bytes. The server maps each authorized event to a new `RealtimeEvent` (ADR-093). This message contains:

- the event ID, the source time, and the ID of the user who caused the event;
- one payload from an explicit list of public event types;
- an optional cursor, which the next section explains.

If an internal event has no public type, the server omits it. Several internal facts can map to one public event. For example, all profile facts become `UserProfileChangedEvent`.

The cursor is not part of the payload. Thus a client can ignore an event type that it does not know and still keep the cursor.

The frame set is small (ADR-094):

```text
client to server:  RealtimeSubscribe (one time)
server to client:  snapshot | event | caught_up | heartbeat | close
```

## Resume after a reconnect

Each replayable event has a cursor: an encrypted token that the client must not read (ADR-091). A client that reconnects sends its last cursor. The server sends the authorized events after that position, and normally continues live.

Resume repairs a short gap. A cursor expires 15 minutes after the server issues it. The server also limits the range of the log that it reads and the number of events that it sends.

When the cursor is missing, expired, or too expensive, the server uses the fallback that the subscription selected:

- `SNAPSHOT`: the server sends the current state in one frame.
- `LIVE_ONLY`: the server starts at the current position and sends no past events. The bundled app uses this mode. It reads current data through ConnectRPC at the position in `caught_up`.

The `caught_up` frame reports the result: `RESUMED`, `SNAPSHOT`, or `LIVE_ONLY`. The server does not create a JetStream consumer for a client. It reads the range of `EVT` directly (ADR-091).

For an inactive server, the app asks to catch up once. The server skips the live queue and closes the connection after `caught_up`. If you select that server during the check, the app can start a live connection from the new cursor (FDR-045).

Typing and other transient signals have no cursor, and the server does not replay them. A client can get an event two times, so it uses the event ID to discard the copy (FDR-045).

## Read the code

- [proto/chatto/realtime/v1/realtime.proto](repo:proto/chatto/realtime/v1/realtime.proto): the frames, the subscription message, and the close codes.
- [proto/chatto/realtime/v1/events.proto](repo:proto/chatto/realtime/v1/events.proto): the payload of each public event.
- [cli/internal/core/my_events_hub.go](repo:cli/internal/core/my_events_hub.go): the hub, its queues, and the authorization for each user.
- [cli/internal/http_server/realtime.go](repo:cli/internal/http_server/realtime.go): the WebSocket handler and the mapping to public frames.
- [cli/internal/core/realtime_replay.go](repo:cli/internal/core/realtime_replay.go): the cursor and the limits of resume.
