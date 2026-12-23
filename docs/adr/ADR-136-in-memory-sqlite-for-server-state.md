# ADR-136: Keep Server State in an In-Memory SQLite Database

**Status:** Proposed
**Date:** 2026-12-23

## Context

`ServerContentView`
([ADR-089](ADR-089-server-content-view.md)) keeps its components in Go maps,
slices, and interned ID tables
([ADR-110](ADR-110-share-process-local-event-id-interning.md)). Each component
has its own indexes, locks, snapshot codec, and size estimate. A new question
about the data often needs a new index, which `Apply`, the snapshot, and the
restore must all maintain.

We want less code and simpler reads. Speed and memory use are not the goal,
but they must stay acceptable.

A spike moved Threads, notification sources, RBAC, and room membership to one
in-memory SQLite database, with snapshot and restore. It compared the result
with commit `63fab2268a`:

| Measurement                                   | Go structures | SQLite       |
| --------------------------------------------- | ------------- | ------------ |
| Production code, complete change              | -             | -1,719 lines |
| Message authorization, 1,000 users            | 1.4 ms        | 1.4 ms       |
| Same, with interaction-scoped read access     | 3.4 ms        | 6.3 ms       |
| Notification work for one post, 1,000 members | 4.5 ms        | 12 ms        |
| Same, 10,000 members                          | 47 ms         | 96 ms        |
| Longest wait of another read, 1,000 members   | 2.8 ms        | 4.0 ms       |
| Same, 10,000 members                          | 29 ms         | 3.5 ms       |
| Cold replay of 127,000 events                 | 0.18 s        | 1.4 s        |
| Snapshot of the content view                  | 153 ms, 39 MB | 32 ms, 54 MB |
| Restore                                       | 340 ms        | 96 ms        |
| Memory                                        | 48 MB         | 51 MB        |
| Server binary                                 | 93.0 MB       | 96.7 MB      |

The data is synthetic: 50 rooms, 100,000 posts, and 1,000 users unless the
table gives another number. All values come from one Apple M4 Max. The shorter
wait at 10,000 members comes from the chunks in this decision, not from
SQLite. The Go structures can use chunks too.

The base includes #4194 and #4199, which removed part of the duplicate state
between Threads, Room Timeline, and notification sources. Against the commit
before them, the change saved about 150 lines more.

## Decision

### One database for server state

Keep the EVT-derived server state in one in-memory SQLite database for each
process. Use `modernc.org/sqlite`, because Chatto builds without cgo.

SQLite also lets Chatto choose between memory and disk for each database. The
schema, the queries, and the reducer pattern stay the same. This decision uses
memory only.

`EVT` stays the only durable source of truth. The database is a projection. It
is never written to a file, and no other code writes to it. `ServerContentView`
keeps its one projector, apply barrier, and EVT sequence.

One reducer applies each event in one transaction. An error leaves no change.
Domain models read through small typed methods and do not contain SQL.

### What stays outside

- Authentication state stays in its own projections, without snapshots. Its
  privacy rules do not change.
- State with another authority stays outside, as ADR-089 defines.
- Message content stays in `EVT`. The database holds references only, as
  [ADR-090](ADR-090-hydrate-room-timeline-payloads-from-evt.md) defines. It
  must not hold decrypted personal data.

### Historical room data

The database holds one row for each message of the complete history: its ID,
EVT sequence, room, thread, author, creation time, and retraction state. It
does not hold the text. A history read has two steps:

1. Select the sequences of the page from projected state.
2. Release the apply barrier, then read these events from `EVT` through the
   bounded cache of ADR-090.

Room Timeline does step 1 today and stays a Go component at first. Until it
moves, both places hold the basic data of each message. If it moves, use one
message table for both. The history cutoff of a member stays in the membership
row, and each history read must apply it.

### Snapshots

The snapshot of the database is its serialized image. The encryption,
publication, and fallback rules of
[ADR-050](ADR-050-ephemeral-encrypted-projection-snapshots.md) apply without
change. This decision replaces two of its rules for this component:

- The payload is a SQLite image, not a protobuf message.
- The contract ID combines the manual semantics token with a hash of the SQL
  schema. A schema change selects a cold replay. There are no migrations.

Use `PRAGMA secure_delete`, so an image does not contain deleted rows. The test
history already fills about two thirds of the 64 MiB payload limit of ADR-050.
Raise this limit before production use. Keep a limit, because it bounds the
memory that a restore can use.

### Rules for reads

An index lookup costs about 1 µs. One lookup is cheap. Several lookups for
each member of a large room are not.

- Read once for each room, not once for each user. Apply limits that differ
  between users in Go.
- Keep a Go cache only where measurements require it. Permission decisions
  and role assignments need one. The reducer clears the affected entries.
- Decide for at most 250 users in one borrow of the apply barrier, then
  release it. Decide completely for each user in one borrow.
- A failed query must fail the operation. It must never look like absence.

### Migration

Move one component at a time. Each move must:

- give the same read results as the previous version on generated histories
  and on a copy of real data;
- reduce the total amount of code; and
- keep the longest wait of other reads within a few milliseconds.

Keep a component in Go if it does not meet these conditions. The database
does not have to hold all server state.

### Possible next step: messages on disk

A later decision can put a message projection on disk, with the encrypted
bodies. It could replace the EVT read cache and much of the hydration code of
ADR-090, and stop the growth of memory with message history. Nobody has
measured this. The largest gain is probably on servers with a remote NATS
cluster. Such a decision must keep these rules:

- Store message bodies only as ciphertext. The loss of a user key then also
  makes the local copies unreadable
  ([ADR-007](ADR-007-per-user-encryption-with-crypto-shredding.md)). Full-text search
  stays separate.
- An edit, a retraction, or a secure deletion also removes the old ciphertext
  from the database file and its write-ahead log.
- Use a separate database with its own EVT position and connections. A disk
  read must not block a permission check.
- The file is disposable. Chatto builds it again from `EVT` if it is absent or
  damaged, as it does for local projection checkpoints
  ([ADR-054](ADR-054-optional-projection-persistence.md)). Servers
  without a persistent disk need a fallback.

To keep this step possible, do not add joins to the message table on frequent
read paths. The badge queries of the spike have such joins. Before the message
table moves, these queries need their own copy of the few fields that they use.

## Alternatives

- **Keep the Go structures.** They are faster and need no new dependency. Each
  new index still needs code in several places. Changes such as #4194 and
  #4199 can continue to remove duplicate state.
- **An in-memory Go database, `cilium/statedb` or `hashicorp/go-memdb`.** These
  give indexes, transactions, and reads that do not block writes. In a
  micro-benchmark, StateDB was several times faster than SQLite for one lookup
  and about twice as fast for 1,000 lookups in one read. They have no joins and
  no snapshot format, so Chatto must keep code for both. They also hold more
  data on the Go heap. StateDB is the second choice if reads that block each
  other become a problem.
- **Turso.** It is compatible with SQLite, but it is not at version 1.0. Its Go
  driver loads a native library at runtime, which conflicts with
  [ADR-002](ADR-002-single-binary-with-embedded-nats.md).
- **DuckDB or a key-value store.** The DuckDB driver needs cgo. Pebble, bbolt,
  and BuntDB do not have joins, and Chatto must keep most index code.
- **A SQLite file on disk for all server state.** It could limit memory and shorten startup. It
  adds a second durable copy with its own privacy, backup, and recovery rules.
- **SQLite for authentication state too.** It gives little benefit and mixes
  state with different snapshot rules.

## Consequences

- A new read is usually one query and possibly one index. Snapshot, restore,
  and size estimates need no code for each component.
- Reads can join all state in the database. Reads that also need a Go
  component still combine the results in Go.
- Notification work for each post costs about twice as much. In large, busy
  rooms, badges and notifications can arrive later.
- Two recipients of one post can be decided at different EVT sequences.
- A cold replay takes about eight times as long. Each schema change causes
  one. Measure it on the largest production history before the first release.
- Memory still grows with the number of messages. This decision does not add
  a cold tier for old history, but it makes one possible.
- Go memory profiles do not show the database. The projection metrics must
  report its size. The metrics label `threads` becomes `server_state`.
- Accounts that are deleted without a leave event no longer gain interactions
  from new messages in a DM.
- Chatto depends on a SQLite port for core state. `NOTICE` must list it, and
  its updates need the tests of this decision.

## Open Questions

- How does a failed query stop an operation? The spike panics. Decide whether
  that is acceptable or whether reads must return errors.
- How long does a change of permission rules block other reads? It reloads all
  rules, and the spike did not measure this.

## Related

- [ADR-033](ADR-033-event-sourced-state-with-projections.md)
- [ADR-050](ADR-050-ephemeral-encrypted-projection-snapshots.md)
- [ADR-088](ADR-088-componentized-projections-behind-one-apply-barrier.md)
- [ADR-089](ADR-089-server-content-view.md)
- [ADR-090](ADR-090-hydrate-room-timeline-payloads-from-evt.md)
- [ADR-109](ADR-109-compute-badge-attention-from-projections.md)
- [ADR-110](ADR-110-share-process-local-event-id-interning.md)
