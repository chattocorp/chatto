# ADR-136: Keep Server State in an In-Memory SQLite Database

**Status:** Rejected
**Date:** 2026-12-23

## Context

`ServerContentView`
([ADR-089](ADR-089-server-content-view.md)) keeps its components in Go maps,
slices, and interned ID tables
([ADR-110](ADR-110-share-process-local-event-id-interning.md)). Each component
has its own indexes, locks, snapshot codec, and size estimate. A new question
about the data often needs a new index, which `Apply`, the snapshot, and the
restore must all maintain. In effect, Chatto maintains its own small database.

We wanted less code and simpler reads. Speed and memory use were not the goal,
but they had to stay acceptable.

## Proposal

Keep the EVT-derived server state, without authentication state, in one
in-memory SQLite database for each process. `EVT` stays the only durable source
of truth. One reducer applies each event in one transaction. The snapshot is
the serialized database image, and a schema change causes a cold replay.
Message content stays in `EVT`, as
[ADR-090](ADR-090-hydrate-room-timeline-payloads-from-evt.md) defines.

A spike moved Threads, notification sources, RBAC, and room membership to
`modernc.org/sqlite`, which needs no cgo. Room Timeline stayed in Go.

## Decision

Do not move server state to an in-memory SQLite database. Keep the Go
structures and continue to remove duplicate state from them, as #4194 and #4199
did.

The spike removed 1,719 lines of production code. This does not justify the
additional memory, the slower replay, and the slower notification work.

### Memory

The table shows the additional physical memory of the process for the complete
content view.

| History                                | State                    | Go structures | SQLite |
| -------------------------------------- | ------------------------ | ------------- | ------ |
| 1,000 users, 100,000 posts             | After a full replay      | 86 MB         | 105 MB |
|                                        | After a snapshot restore | 78 MB         | 72 MB  |
| 10,000 users, 100,000 posts, 60 `@all` | After a full replay      | 167 MB        | 431 MB |
|                                        | After a snapshot restore | 172 MB        | 204 MB |
| 1,000 users, 1,000,000 posts           | After a full replay      | 523 MB        | 876 MB |
|                                        | After a snapshot restore | 414 MB        | 698 MB |

- The process uses much more memory than the database image contains. For
  1,000,000 posts, the image has 283 MB. The memory allocation of the driver is
  the probable cause. We did not prove this.
- Room Timeline and the database both hold the basic data of each message. A
  move of Room Timeline would remove this duplicate.
- A database in one contiguous block used 520 MB after the restore of the
  largest history, but 1,026 MB after its full replay.
- Snapshot and restore need similar additional memory in both versions. For
  1,000,000 posts, it is more than 900 MB.

More compact IDs and more tuning could reduce the difference. That work would
again be storage code that Chatto must maintain.

### Other measurements

| Measurement                                   | Go structures | SQLite  |
| --------------------------------------------- | ------------- | ------- |
| Message authorization, 1,000 users            | 1.4 ms        | 1.4 ms  |
| Same, with interaction-scoped read access     | 3.4 ms        | 6.3 ms  |
| Notification work for one post, 1,000 members | 4.5 ms        | 12 ms   |
| Same, 10,000 members                          | 47 ms         | 96 ms   |
| Cold replay of 127,000 events                 | 0.18 s        | 1.4 s   |
| Snapshot of the content view                  | 153 ms        | 32 ms   |
| Restore                                       | 340 ms        | 96 ms   |
| Server binary                                 | 93.0 MB       | 96.7 MB |

All data is synthetic and comes from one Apple M4 Max. The base is commit
`63fab2268a`. The memory values of the two larger histories come from one run
each. We did not test a copy of production data.

### Other results

- The database image for 10,000 users and 60 `@all` posts has 132 MB. The limit
  of [ADR-050](ADR-050-ephemeral-encrypted-projection-snapshots.md) for one part
  is 64 MiB, so Chatto would not publish this snapshot.
- Permission checks needed a Go cache in addition to the tables.
- A review found defects in the spike, for example different results for
  repeated event IDs and a panic after a failed write. They can be corrected
  and are not the reason for this decision.

## Alternatives

- **StateDB or go-memdb.** These in-memory Go databases give indexes,
  transactions, and reads that do not block writes. They have no joins and no
  snapshot format, so Chatto must keep code for both. In a small benchmark, the
  same data used 78 MB of Go heap in maps, 168 MB in StateDB, and 385 MB in
  go-memdb.
- **Turso.** It is compatible with SQLite, but it is not at version 1.0. Its Go
  driver loads a native library at runtime, which conflicts with
  [ADR-002](ADR-002-single-binary-with-embedded-nats.md).
- **DuckDB or a key-value store.** The DuckDB driver needs cgo. Pebble, bbolt,
  and BuntDB do not have joins, and Chatto must keep most index code.
- **A SQLite file on disk for all server state.** It adds a second durable copy
  with its own privacy, backup, and recovery rules. We did not measure it.

## Consequences

- Each component keeps its own snapshot codec.
  [ADR-137](ADR-137-indexed-tables-for-projections.md) gives the components a
  shared Go implementation for their indexes.
- Notification work can decide for a limited number of recipients in one borrow
  of the apply barrier. In the spike, groups of 250 users reduced the longest
  wait of another read from 29 ms to 3.5 ms for 10,000 members. This does not
  need SQLite. Each group must read all facts that its decisions use, which
  includes thread follows.
- This decision does not reject SQLite on disk for other data. A disposable
  message projection with encrypted bodies could reduce memory. It needs its
  own decision and measurements, and rules for the deletion of old ciphertext
  ([ADR-007](ADR-007-per-user-encryption-with-crypto-shredding.md)).

## Related

- [ADR-033](ADR-033-event-sourced-state-with-projections.md)
- [ADR-050](ADR-050-ephemeral-encrypted-projection-snapshots.md)
- [ADR-088](ADR-088-componentized-projections-behind-one-apply-barrier.md)
- [ADR-089](ADR-089-server-content-view.md)
- [ADR-090](ADR-090-hydrate-room-timeline-payloads-from-evt.md)
- [ADR-109](ADR-109-compute-badge-attention-from-projections.md)
- [ADR-110](ADR-110-share-process-local-event-id-interning.md)
