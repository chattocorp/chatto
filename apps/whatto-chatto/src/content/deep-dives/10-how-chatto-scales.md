---
title: How Chatto scales
summary: What grows when a community grows, what each extra process gives you, and where the limits are today.
icon: icon-[lucide--trending-up]
---

A Chatto server serves one community (ADR-115). The design assumes that one process can serve that community. A larger community needs a larger process, not more processes. More processes are mainly for redundancy.

This chapter looks at the cost of each part of Chatto. It tells which costs grow with the history, which grow with the connected users, and which grow with the number of processes.

## Scale up, not out

Chatto does not split one community into shards. All domain facts of a server go into one stream, `EVT` (ADR-034). Each process reads the complete stream and keeps its own projections of it. Each process also runs the complete set of domain services. Chatto does not promise that you can scale one service separately from the others (ADR-115).

This keeps the system simple. A request stays in the process that received it, and no process asks a different process for data. The cost is that each process must be large enough for the complete community.

To serve more communities, you run more Chatto servers. Each server has its own data and its own processes.

## What grows with the history

`EVT` keeps each fact for the life of the server. Its size on disk grows with the history. JetStream stores it on disk.

Projections are in memory, and memory is the important limit. The large projections keep one compact entry for each message. They do not keep the message text. When a request needs the text, Chatto reads the fact from `EVT` (ADR-090).

Chatto measured this cost on a copy of its largest production server (ADR-110). In that measurement, the Server Content View and the notification decision index together used about 600 bytes per message. At that rate, one million messages need about 600 MB per process. The notification source index is now part of the Server Content View. These measures keep the number small:

- An event ID is stored once in a table for the process. The indexes use a small number in its place.
- A record for one message contains no Go pointers. The garbage collector then has less memory to scan.
- Values that other fields give are not stored. Chatto computes them when a request reads them.

ADR-110 names a possible next step: a cold tier for old history. Old messages would then not need memory in each process. Chatto does not have this tier today.

## Reading old messages

A timeline read takes a compact plan from the projection. Then it reads the full facts from `EVT`, outside the lock of the projection (ADR-090). A page of 50 messages reads only the facts of those 50 messages.

Each process keeps recent reads in a cache. An entry stays for 15 minutes after its last use. The cache holds 256 MiB at most. The configuration keys `core.evt_read_cache_idle_ttl` and `core.evt_read_cache_max_bytes` change these values. The cache is disposable. When it loses an entry, Chatto reads the fact from `EVT` again.

## Start time

A process starts with empty projections. It replays the history to fill them. Thus, the time to start grows with the history.

Projection snapshots make the start shorter (ADR-050). The process loads a saved copy of a projection and replays only the facts after it. A snapshot is never necessary. If it is missing or not usable, the process replays the full history. Each projection decides if it uses snapshots, and most projections do not need them (ADR-054). A different chapter explains snapshots.

## What grows with connected users

Each connected client has one realtime connection. A simple design gives each connection its own NATS subscription. NATS then copies each event once for each connection, and the server decodes it once for each connection.

Chatto does not do this. Each process has one hub with one subscription (ADR-049). The hub does the shared work once for each event:

1. It reads the subject and discards facts that no client can get, such as encrypted message bodies, before it decodes them.
2. It decodes the event one time.
3. It waits one time for the projections that authorization needs.
4. It checks the permissions of each connected user. Connections of the same user share a room cache when they have the same privileged mode and selected roles.
5. It gives the same decoded event to each permitted connection.

For a message post, the hub also decrypts the body one time and gives the result to all permitted connections.

For each live event, NATS sends one copy to each process. The server still checks permissions and writes to each permitted WebSocket. When the hub first builds a room cache, it reads the visible room IDs without assembling the full room directory.

Each connection has a queue with a limit for the number of events and a limit for bytes. A slow client that goes over a limit loses its connection. The other clients do not wait for it. The disconnected client connects again and gets the current state.

## What each extra process gives

You can run more than one process for one server (ADR-115). A different chapter explains how they stay correct. An extra process gives these advantages:

- **Redundancy.** When one process stops, the others continue to serve.
- **More connections.** Each process serves only its own connections, so the work for each connection is divided between the processes.
- **More request capacity.** A request stays in the process that received it.

An extra process does not reduce these costs:

- Each process keeps all projections. Memory for each process does not become smaller.
- Each process receives each live event and applies each fact.
- All writes go to the one `EVT` stream.

## Heavy work in separate processes

Some work needs much CPU or disk, but no direct part in a request. Chatto can move this work to a runtime unit (ADR-041). A runtime unit runs inside `chatto run`, or as its own process. Both modes use the same code and the same NATS contract.

- **Message search.** The bundled search provider keeps a full-text index on its own disk (ADR-055). It answers queries over NATS. More than one provider can answer from the same queue. The main process still checks which results the user can see.
- **Media processing.** The conversion of videos and animated images can run in the standalone unit `chatto asset-processing`.
- **Metrics.** The metrics exporter reads NATS and does not need the main process.

Background jobs share their work through durable consumers (ADR-123). Each job pool has its own workers, so a slow pool cannot delay a different pool. Rare job types, such as cleanup, share one pool. All processes share the same queue, so more processes give more workers.

## Files

Files are not in projections. By default, Chatto keeps them in a NATS object store. For a large server, you can use S3-compatible storage (ADR-021). Each file records where it is, so a server can change to S3 without moving its old files.

## Read the code

- [docs/architecture/INDEX.md](repo:docs/architecture/INDEX.md): the system map.
- [pkg/events/intern/doc.go](repo:pkg/events/intern/doc.go): the compact tables that keep projection memory small.
- [cli/internal/config/assets.go](repo:cli/internal/config/assets.go): the limits of the read cache.
- [cli/internal/core/my_events_hub.go](repo:cli/internal/core/my_events_hub.go): the realtime hub of each process.
- [cli/internal/runtimeunit/runtimeunit.go](repo:cli/internal/runtimeunit/runtimeunit.go): the supervisor of runtime units.
- [cli/internal/search/service.go](repo:cli/internal/search/service.go): the search service of the main process.
