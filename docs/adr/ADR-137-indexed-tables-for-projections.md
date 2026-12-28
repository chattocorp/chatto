# ADR-137: Indexed Tables for Projections

**Status:** Accepted
**Date:** 2026-12-23

## Context

Many projections find the same rows by more than one key. Each one keeps its
own Go maps and must update all of them for each event, deletion, and snapshot
restore. A missed update gives a wrong answer without an error. For example,
notification rows had four maps with their own code for insertion and removal.

[ADR-136](ADR-136-in-memory-sqlite-for-server-state.md) rejected SQLite for
this state because of its memory use and slower replay. The repeated index code
stayed. The goal is now correctness: write this code once and test it well.

## Decision

The `pkg/events/table` subpackage gives a typed in-memory table with a primary
key and automatic secondary indexes. It is optional and uses only the Go
standard library, as `intern` does
([ADR-110](ADR-110-share-process-local-event-id-interning.md)). It is in the
event framework because Authling has the same type of indexes
([ADR-056](ADR-056-extractable-nats-event-sourcing-framework.md)).

Use a table when a projection finds rows by more than one key, or when it
removes related rows together. Follow these rules:

- Store each change with `Put`. Reads return copies, so no code can change an
  indexed field without the index. A forgotten `Put` loses the change.
- Remove related rows with `DeleteAll` on an index.
- Use interned IDs in rows and keys when many rows repeat them.
- Keep the projection lock, event rules, and snapshot codec in the projection.
  Snapshots contain rows. The restore inserts them and thus builds the indexes.
- Use `EstimatedBytes` for the memory estimate of the projection. The table
  knows its own layout. A test compares the estimate with the real heap.
  For ordinary maps, slices, and single values, use the `memsize` package. Do
  not use a fixed size for each entry.

Do not use a table for the row storage of Room Timeline. Its layout uses dense
event handles and has special memory limits. Do not add a query language,
joins, or transactions to the package.

Room membership, room invitations, and Notifications use the table first.
The Users projection stores email claims by digest with an index by user,
and bots by ID with an index by owner.
It keeps maps for profiles that change in place, login claims with one
lookup key, and avatar reference counts.
The RBAC projection stores role assignments by user and role, with indexes by
user and by role. The Mentionables projection stores one claim for each owner,
with an index by handle.
Room bans and call participants have an index by room. External identity claims
have an index by user, and the message owners of assets have an index by author.
The Users and Mentionables projections share one table type for the encryption
keys of user data. The Content Keys projection has its own compact rows. Both
have an index by user, because key shredding removes all keys of a user.

Keep ordinary maps when a table does not remove duplicate state:

- Data with one lookup key, such as roles and room catalog entries.
- Ordered lists, such as reactions, room groups, and attachment messages.
- Lists that a snapshot stores as facts, such as the children of an asset.
- Data where a second index costs more memory than a rare scan costs time, such
  as thread interactions.

### Measurements

| Measurement                            | Separate maps | Table   |
| -------------------------------------- | ------------- | ------- |
| 200,000 memberships, retained heap     | 27.6 MB       | 12.1 MB |
| 200,000 notifications, retained heap   | 60.5 MB       | 62.3 MB |
| Same, after all of them expired        | 26.3 MB       | 26.4 MB |
| Scan of these notifications for alerts | 2.0 to 3.3 ms | 1.2 ms  |

Replay times were similar. The membership result needs interned IDs. For the
data structures without the ID text, one membership needed 106 bytes in the
maps, 44 bytes in a table with interned IDs, and 133 bytes in a table with
string keys. Notifications already used compact rows with interned IDs.

The data in the table above is synthetic and comes from one Apple M4 Max. The
base is commit `f075b4ab73`.

We also compared both versions on a copy of the largest production server, as
ADR-110 requires. The copy had 233,587 EVT records and 106,644 notification
records, with 7,651 current memberships and 47,826 current notifications.

| Measurement on the production copy | Separate maps   | Table           |
| ---------------------------------- | --------------- | --------------- |
| Memberships, retained heap         | 1.35 MB         | 0.93 MB         |
| Notifications, retained heap       | 13.0 MB         | 13.2 MB         |
| Scan of notifications for alerts   | 0.50 to 0.77 ms | 0.33 to 0.36 ms |

- Snapshot bytes and a digest of the read results were the same. The digest
  also covered eight points of a notification replay in which the clock
  followed the events.
- Each version restored the snapshots of the other. This covers an upgrade and
  a rollback.
- The copy had no room invitations and no call notifications. Only the
  synthetic histories cover these: 40 random room histories and 30 random
  notification histories gave the same snapshot bytes and read results.

With 10,989 active follows on the production copy, the Threads projection
retained 9.94 MB with indexes by thread and by user, down from 10.04 MB with
separate maps. In a stress test with 200 users and 5,000 active follows each,
the table needed about 16% more memory than the maps (80 MB versus 69 MB).

A synthetic test with 20,000 users and 40,000 role assignments compared the
RBAC and Mentionables projections. The list of users with a role took 55 µs,
down from 1.5 to 2.2 ms. Role assignments retained the same 7.6 MB, and
mention handles retained 33.2 MB, down from 39.4 MB. The replay of role
assignments took 16 to 26 ms, up from about 9 ms.

We compared role assignments, mention handles, room bans, call participants,
external identity claims, and asset owners in one run on the production copy.
Reads were the same at four points of the history. Snapshot bytes were also the
same, and each version restored the snapshots of the other. User Auth has no
snapshots. Reads also matched after each of 2,944 events for calls, bans, and
room changes.

| Retained heap on the production copy | Separate maps | Table   |
| ------------------------------------ | ------------- | ------- |
| Mentionables                         | 5.22 MB       | 4.52 MB |
| Assets                               | 4.00 MB       | 3.85 MB |
| User Auth                            | 1.05 MB       | 0.95 MB |
| Room directory, including bans       | 1.02 MB       | 1.05 MB |
| RBAC                                 | 0.03 MB       | 0.04 MB |
| Call state                           | 0.03 MB       | 0.06 MB |

Replay times were the same. The copy had only 5 role assignments, 1 ban, and 56
external identities. For these, the synthetic histories are the main evidence.
With 50,000 synthetic accounts, external identity claims needed 3% more memory
when half of the accounts had a link, and 7% more when all had one.

With 20,000 synthetic users and two encryption keys each, Users retained
13.0 MB, down from 20.5 MB. Mentionables retained 11.3 MB, down from 18.8 MB,
and Content Keys 8.6 MB, down from 9.0 MB. The removal of the content keys of
one user took 2 to 3 µs, down from 0.4 to 0.5 ms.

On the production copy, with 4,498 encryption keys, Users retained 5.93 MB,
down from 6.74 MB. Mentionables retained 3.71 MB, down from 4.52 MB, and
Content Keys 0.95 MB, down from 1.05 MB. Snapshot bytes and reads were the
same, and each version restored the snapshots of the other.

## Alternatives

- **Keep separate maps.** This needs less code at first, but each projection
  must prove again that its indexes are correct.
- **StateDB or go-memdb.** ADR-136 shows their larger memory use.
- **Rows as separate heap objects with pointer indexes.** The first version
  worked in this way. It used 43.1 MB for the memberships, because it kept each
  ID pair in the row and in the map key.

## Consequences

- Index maintenance has one implementation. Its test compares each index with
  a full scan after each of 5,000 random changes.
- Production code grows by about 225 lines. The package has 260 lines, and the
  first three projections became 35 lines shorter.
- A read copies the row. Rows must stay small.
- The table releases the memory of deleted rows, but the Go maps for keys do
  not shrink. This was also true for the separate maps.
- Snapshot formats and contracts do not change. An upgrade or rollback needs
  no cold replay.
- The projection diagnostics show one `memberships` value instead of separate
  values by room and by user.

## Related

- [ADR-033](ADR-033-event-sourced-state-with-projections.md)
- [ADR-056](ADR-056-extractable-nats-event-sourcing-framework.md)
- [ADR-110](ADR-110-share-process-local-event-id-interning.md)
- [ADR-136](ADR-136-in-memory-sqlite-for-server-state.md)
