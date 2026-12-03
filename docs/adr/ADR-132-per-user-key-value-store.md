# ADR-132: Keep Client-Only Member State in a Per-User Store

**Date:** 2026-12-03

**Status:** Proposed

## Context

Some per-member state concerns only the client: which messages a member hid,
which notices a member dismissed. Today each such value needs its own
protobuf event, server code, and API. Issue
[#3253](https://github.com/chattocorp/chatto/issues/3253) asks for one generic
store instead. Hidden messages and threads
([FDR-062](../fdr/FDR-062-hidden-messages-and-threads.md)) are the first
user.

The current per-user state uses three mechanisms:

| State                                                                  | Storage         | Why there                                   |
| ---------------------------------------------------------------------- | --------------- | ------------------------------------------- |
| Time zone, time format (`UserServerPreferencesChangedEvent`)           | EVT             | Other members can see the shared time zone. |
| Notification policy (`UserNotificationPolicyChangedEvent`, FDR-012)    | EVT             | The server decides delivery from it.        |
| Presence choice (`presence.{userId}`, FDR-011), read markers (ADR-028) | `RUNTIME_STATE` | Latest value; the server uses it.           |

The server never reads the new state. It only stores it for the member.

Requirements:

1. **Clients are untrusted.** The store must not become file storage. The
   limits are a primary design goal.
2. **Sync-ready.** `@chatto/client` keeps a complete copy of the member's
   data. It loads all of it after it connects. Each change reaches all
   sessions of the member, on all devices.
3. Chatto runs with several replicas. NATS is the primary data store. No
   design can use process-local state for correctness.
4. No new NATS stream, bucket, or durable consumer (NATS Diet,
   [#3953](https://github.com/chattocorp/chatto/issues/3953)).

The store holds data about **one server**, such as the hidden messages or the
dismissed notices of that server. That server already knows everything that
such an entry refers to. Data **across servers**, such as the server
catalogue and UI preferences, does not go into the store of any server.
[ADR-125](ADR-125-store-user-data-in-the-users-own-pds.md) owns it: it stays
on the device or in the user's own AT Protocol PDS.

## Decision

### 1. Where the data lives: one record per member in `RUNTIME_STATE`

Each member has at most one record, `user_store.{userId}`. It is a protobuf
`runtime_state.v1.UserStore`: a version number and a list of entries. Each
entry has a key, a value, and the version of its last change.

| Option                                            | Result                                                                                                                                                                                                                                                                                |
| ------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **A: EVT**                                        | Rejected. The audit log (FDR-021) and every projection on every replica read EVT. History grows with each hide and unhide forever. Replay and projection memory grow with it. The facts are not domain facts (`chatto-event-sourcing`: add EVT events only for durable domain facts). |
| **B: one `RUNTIME_STATE` key for each entry**     | Rejected. An exact quota needs a sum over many keys, which needs a list or a counter record. A snapshot needs a filtered listing at each connect. Key names show the hidden message IDs in plain text.                                                                                |
| **C: a new bucket**                               | Rejected. It adds HA assets on each NATS server (#3953).                                                                                                                                                                                                                              |
| **D: one `RUNTIME_STATE` record for each member** | **Recommended.** ADR-036 puts latest-value user state in `RUNTIME_STATE`. One record gives an exact quota, a snapshot with one read, and one key to delete.                                                                                                                           |
| **E: the Chatto server as an AT Protocol PDS**    | Rejected. A PDS is general storage by design. Identity must not be per server. Many servers are not publicly reachable. AT Protocol spaces are an alpha (ADR-125).                                                                                                                    |

The quota (section 4) keeps the record small. Thus a write can replace the
complete record, and a snapshot can return all of it.

Backup and restore include `RUNTIME_STATE`, so they include the store. EVT
replay does not rebuild it, and nothing needs to replay: no projection reads
it.

### 2. Writes: compare-and-set on the record

`ChangeUserStore` takes up to 100 changes. Each change sets or deletes one
key. A change can have an expected entry version (0 means "the key does not
exist").

The server checks the rate limit, reads the record through the stream leader,
applies all changes, checks all limits, increments the record version, and
writes with KV revision OCC. On a revision conflict, it reads again and
applies the request again, so preconditions are checked against the new
state. The request applies completely or not at all.

- Without an expected version, the last write wins for that key.
- With an expected version, a stale write fails with `ABORTED`. A client
  that stores a document in one value uses this.
- Two devices that change **different** keys never conflict. The server
  merges them. Thus a set, such as hidden items, uses one key for each item.

### 3. Encryption and account deletion

The server encrypts the record with the member's user-PII DEK (ADR-007). The
AAD binds the user ID and the key family. Keys and values are both inside the
envelope. This is encryption at rest. The server can read it; the client
does not encrypt end to end.

- Account deletion requests crypto-shredding before other steps (ADR-007).
  From that moment, the record is unreadable, also in old backups.
- `DeleteUser` then deletes the key, as it removes the presence choice
  today. The existing `user_key_shredding` job also deletes the key, so a
  failed delete is retried. No new job type or consumer is needed.

### 4. Limits

| Limit                                                  | Value                                                               | Enforcement                                 |
| ------------------------------------------------------ | ------------------------------------------------------------------- | ------------------------------------------- |
| Key                                                    | 1 to 128 bytes, `[A-Za-z0-9]` then `[A-Za-z0-9._-]`; case-sensitive | Exact, per request                          |
| Value                                                  | 8 KiB                                                               | Exact, per request                          |
| Keys for each member                                   | 2,000                                                               | Exact, on the record                        |
| **Total for each member** (sum of key and value bytes) | **128 KiB**                                                         | **Exact, on the record**                    |
| Changes for each request                               | 100                                                                 | Exact, per request                          |
| Write requests                                         | 30 per minute, burst 10, for each account                           | Shared bucket of the rate limiter (ADR-131) |

All replicas write the same record with revision OCC. Thus the quota is
**exact on all replicas. The worst-case overshoot is zero.** The rate limit
is as exact as ADR-131's shared backend.

A write that passes a limit fails with `RESOURCE_EXHAUSTED` and a reason
(`key_count`, `total_size`, `value_size`). No entry is removed
automatically.

Cost: 128 KiB is about 1,900 hidden messages (about 67 bytes each, FDR-062). One film of 2 GB needs more
than 16,000 accounts. One abusive account writes at most 30 × 128 KiB, about
4 MiB per minute, to the bucket. A normal write is a few KiB.

The same limits apply to bots. A bot is an account, and `@chatto/client`
applies the filters for it.

### 5. Generic keys, not server-known namespaces

The alternative is a fixed list of namespaces that the server knows, each
with its own limits and value schema. For example, `hidden` with empty values
and message IDs as keys.

**Recommendation: generic keys with one quota.** The quota, not the schema,
stops abuse. A server schema cannot check presentation meaning. A
server-known namespace needs a server release for each new client feature,
which is the cost that #3253 wants to remove.

Keys are case-sensitive, because Chatto IDs are: a message ID is `E` and 14
NanoID characters from `[0-9A-Za-z]` (`cli/internal/core/ids.go`, ADR-026).

Namespace convention: the first key segment is the namespace. `chatto.` is
reserved for keys that `@chatto/client` documents, such as
`chatto.hidden.{messageId}`. Other applications use their own first segment.
The server does not enforce ownership: all clients of a member act as that
member. `@chatto/client` ignores an entry that it cannot parse and never
writes over it.

### 6. Public API and sync

`MyAccountService` gets two RPCs:

- `GetUserStore` returns all entries and the record version.
- `ChangeUserStore` applies a batch (section 2) and returns the new entry
  versions and the record version.

After a successful write, the server publishes the new public payload
`ViewerUserStoreChangedEvent` with `publishUserPubSubEvent`. It contains
`version`, `previous_version`, and the changed entries with their values
(deletions without a value). The quota limits the payload size.
`StreamMyEvents` delivers it only to the sessions of that account. It is a
cursorless viewer event, like `ViewerPresencePreferenceChangedEvent`, and
reaches sessions on all replicas through `live.sync`.

`@chatto/client` keeps one `UserStore` for each server session:

1. After each connect and at each projection reset (`onReset`), it reads
   `GetUserStore` and replaces its copy.
2. It applies an event only when `previous_version` equals its version. It
   ignores an event with a version that is not newer. For any other event, it
   reads the snapshot again. Events from two replicas can arrive out of
   order; this rule makes the copy converge.
3. It writes optimistically: it shows the change at once as pending, then
   applies the response. A failure removes the pending change and reports
   the error object to the host. Pending changes stay above incoming events
   until their response arrives.
4. At `onSessionEnded`, `onUserDeleted`, and `onDispose`, it clears the copy.

A read of the complete snapshot is the recovery rule for every gap. The quota
makes it cheap.

Known quirk: an event can be lost, for example in a slow consumer. If no
later event arrives, that session stays stale until its next reconnect.
We accept this.

### 7. Older servers

An older server returns `UNIMPLEMENTED` for `GetUserStore`. The client marks
the store as unavailable, as it does for room notices. Features that need the
store do not show their controls. Nothing else changes, so the minimum
connectable server version stays the same. During a rolling upgrade, an old
replica can also return `UNIMPLEMENTED`. The client tries again after the
next reconnect.

### 8. The boundary rule

> Put a value in the user store only if the server never needs to read it.
> If the server must act on the value (permissions, notifications, delivery,
> moderation, or what other members see), it is domain or runtime state with
> its own record.

| Case                        | Fits?              | Why                                                                                                                                       |
| --------------------------- | ------------------ | ----------------------------------------------------------------------------------------------------------------------------------------- |
| Hidden messages             | Yes                | Only the member's view changes.                                                                                                           |
| Hidden threads              | Yes, with unfollow | The view part is in the store. The server part (Threads list, followed-thread notifications) is the existing unfollow (FDR-002, FDR-044). |
| User muting (FDR-063)       | No                 | The server must filter notifications by author.                                                                                           |
| User blocking (FDR-064)     | No                 | The server enforces it.                                                                                                                   |
| Dismissed notices (FDR-054) | Yes                | Presentation only. A later change can sync them.                                                                                          |
| Server catalogue (ADR-112)  | No                 | It is data across servers. A server that stores it learns the other servers of its members (ADR-125).                                     |
| Last-read markers           | No                 | The server computes unread state and notifications from them. They stay in `read.*` (ADR-028).                                            |

### 9. Unread markers and notifications for hidden content

The server does not know what a member hid. Code check:

- The room Unread state uses the newest root message after the read marker
  (`cli/internal/core/room_unread.go`). A hidden newest message keeps the
  room Unread until the member opens it. Opening the room marks it read.
- Mentions and replies in a hidden message or thread still create
  notification occurrences (FDR-012), and push still sends them. The server's
  unread counts include them.
- `NotificationStore` already says that a host that hides notifications
  derives its own counts.

**Recommendation:** accept the room Unread quirk and push. In
`@chatto/client`, omit occurrences whose target is hidden from lists and
derived counts. Do not add server state.

### 10. Placement

Following `chatto-client-placement`: the facade (`src/api/userStore.ts`), the
`UserStore` (`src/server/`), and the hidden-items filter go into
`@chatto/client`, because bots and other frontends need them. The Settings
list and the menu actions go into the frontend. Feature code in
`@chatto/client`, such as the hidden-items filter, uses the `UserStore`
through its typed interface and never calls the RPC facade directly, so that a
different backing can replace it later (the storage adapter seam of ADR-125,
decision 6).

## Consequences

- A new client-only feature needs no protobuf event, no server change, and
  no migration. It needs only a documented key in `@chatto/client`.
- The store adds no stream, bucket, consumer, watcher, or projection. Each
  write is one KV write and one Core NATS publish. Each connect is one leader
  read.
- The server cannot act on store values. A feature that later needs server
  behavior moves to its own record.
- A third-party client that does not use `@chatto/client` ignores hidden
  items. Hiding is not access control.
- Each write replaces the complete record. The quota bounds this cost.
- A session can stay stale until reconnect after a lost event.
- The quota is shared by all applications of a member. One application can
  fill it for the others.

## Decisions for Review

1. Storage: one `RUNTIME_STATE` record for each member (section 1).
2. Concurrency: last write wins for each key, with an optional expected
   version (section 2).
3. Encryption with the user-PII DEK (section 3).
4. Limits: 128 KiB total, 2,000 keys, 8 KiB values, 128-byte keys, 30 writes
   per minute; same for bots (section 4).
5. Generic keys, not server-known namespaces (section 5).
6. Events carry the changed entries; a gap reads the snapshot again
   (section 6).
7. Accept the Unread and push quirk; filter in the client (section 9).

## Related

- [ADR-007](ADR-007-per-user-encryption-with-crypto-shredding.md), [ADR-036](ADR-036-runtime-state-kv-boundary.md), [ADR-111](ADR-111-move-client-state-into-chatto-client.md), [ADR-125](ADR-125-store-user-data-in-the-users-own-pds.md), [ADR-131](ADR-131-shared-rate-limiter.md)

## Open Questions

- Should Settings show the used quota?
- Should dismissed notices move to the store, or stay on the device?
