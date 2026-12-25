# ADR-139: Persist Latest Message GenUI Views in RUNTIME_STATE

**Date:** 2026-12-25

## Status

Accepted.

## Context

[Poll Bot](https://github.com/chattocorp/chatto/issues/4277) posts a question
once. Each vote can change the results for every prior voter. We need to
recover the last display after an ordinary restart without retaining each
render or sending results to people who have not voted. Replaying the
first voting form after a poll closes would present an obsolete action.

## Decision

### Identity and storage

One bot-authored message can have one GenUI attachment. Its identity is the
original message event ID in the server. Resolve an echo to its original
reply. The echo has no independent attachment or producer. The original
author account owns publication across key rotation. A bot owner, moderator
or holder of another bot's key cannot publish as that account.

| Data                                       | Authority and retention                                                        | Recovery                                                                               |
| ------------------------------------------ | ------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------- |
| Text and presence of an attachment         | Existing encrypted body and an additive indication on the original post in EVT | Replay restores the message and identifies the attachment. Older posts lack it.        |
| Initial shared document                    | First version of the runtime view                                              | Replacement discards it. Never replay it as a default.                                 |
| Shared view and personal overrides         | One encrypted latest snapshot per original message in RUNTIME_STATE            | Reload and restart read the current snapshot. EVT alone cannot rebuild it.             |
| Change notices and action delivery         | Transient, without EVT history                                                 | Fetch current state after reconnect. Do not replay clicks.                             |
| Votes, duplicate handling and poll closure | Bot-owned application state                                                    | The bot decides what it can recover. A rendered tally cannot restore individual votes. |

This follows ADR-036 and ADR-090. A durable encrypted document in the
message body would either preserve stale controls or require a body edit
per render. A volatile cache would require a running producer to render
after every restart. File-backed latest values let readers see retained
results while the bot is offline.

### Write one complete snapshot

For the prototype, store the optional shared view and the map of personal
views together. An absent override in an intact snapshot means use the
shared view. Separate keys would make a lost override look like an explicit
clear. A single conditional write also enforces a hard size bound across
replicas. It costs a full rewrite per update and serializes changes to one
message. Revisit this choice before supporting large audiences.

Use a storage protobuf under ADR-084 and ADR-114. Key it by room and
canonical message. Keep viewer IDs and documents out of keys, logs and
diagnostics. Protect the snapshot with the producer's content key and
encrypt each personal document under the viewer's content key as well
(ADR-007). Bind the server, room, message, producer, audience, viewer where
applicable and view identity to the encrypted data. Never substitute a
shared form for a personal document that cannot be decrypted.

Start with at most 128 personal views and 256 KiB for the complete encoded
record, including encryption overhead. Both limits apply. Rate-limit writes
per producer and instance. Coalesce updates to prior voters. Reject excess
writes explicitly and leave the previous snapshot intact. The bot must
handle capacity errors and must not report a successful display update
until it commits. These are prototype limits, not a promise of 128 voters
for every document size.

Use the [v1 contract](../../schema/genui/v1/README.md) for every document.
Preserve the received JSON text for the byte limit. Reject invalid or
unsupported documents in full. Render literal text only. Never run supplied
code, interpret HTML or load external resources. Keep routing, identity,
audience and revision outside the document.

### Publication and ordering

1. Validate the text, document and grants. Bind the attachment indication
   and initial document to the message retry fingerprint (ADR-117).
2. Commit the message first. Only the original successful append may
   create the initial snapshot. A retry returns the canonical identity
   and current availability. It never writes the first document again.
   A crash between commits leaves a readable message with unavailable UI.
   Report this partial outcome so the bot can recover the same instance.
3. Replace or clear one audience at a time. Read the current snapshot from
   the leader. Require the producer's expected revision and use KV
   compare-and-set. On conflict, refresh and recompute from current bot
   state. Do not retry an obsolete render against a newer revision.
4. Keep an empty snapshot after clearing the final view. Clearing a
   personal view exposes the current shared view. Clearing the shared
   view preserves personal views. Permanent removal is a durable change
   to the attachment in EVT. No subsequent write may reopen it.

Give every snapshot a fresh opaque revision and each replaced view a fresh
opaque ID. Bind a click to the canonical message, effective view ID and
action ID. A change to Alice's view must not invalidate Bob's unchanged
button. When a clear exposes a previous shared form, issue a fresh effective
identity for that transition so an old click cannot become valid again.
For example, rotate the shared view ID on a personal clear. This also
invalidates other outstanding clicks on that shared view.
Never compare IDs numerically.

### Access, delivery and recovery

Apply current message access, membership, history and thread rules to the
original and the requested context. Check these on publication, targeting,
reads, subscriptions, delivery and actions. Targeting grants no access.
Require the bot's explicit scoped `genui.publish` permission within its
owner's current authority. Posting also requires the ordinary post grants.
Require `genui.interact` for clicks. Neither grant implies the other or
message access. Use explicit grants without automatic upgrade grants
(ADR-113). Suspend delivery and actions on lost producer authority.

Resolve the effective view on the server. Never send the map to a client.
Read after timeline selection, outside the projection barrier. Send
content-free invalidations from committed KV changes (ADR-012 and ADR-091).
Compare view identities to
notify only the affected viewer for a personal replacement. After a
watch gap, refresh all authorized mounted views. Refresh all mounted
views after reconnect, including cursor resume. Discard reads started
before a newer invalidation or session change. Purge client state on access
loss. Exclude views from search, previews, notifications and shared caches.

Recheck the current effective control and producer availability at dispatch.
Reject disabled, absent or stale controls. Resolve action data from the
authorized document and actor identity from authentication. Route through
Chatto only. Give each submission a retry identity. The bot must deduplicate
repeated delivery and enforce poll rules. A transport acknowledgement
does not confirm a vote. Never automatically resubmit an uncertain action.

Disconnect disables actions. Require the bot to reconcile with its own
state before resuming after a lost connection or restore. Ordinary cache
loss triggers an authorized read. For missing or corrupt runtime state,
show fallback text. Only an authorized producer can explicitly recover by
publishing a complete, reconciled snapshot with new identities, conditional
on the observed state. If required keys or votes are lost, leave the UI
unavailable. On backup restore keep restored views unavailable until
reconciliation. Never use an old snapshot as proof of current authority.

### Privacy and cleanup

Views have no independent expiry. Retain them only while the attachment
and accounts remain eligible. A text edit keeps the instance. Retraction,
attachment removal, room deletion, bot deletion or key erasure immediately
stops access to affected content. Revoke a departed viewer's access and
erase their private data. Preserve a blocked override if that account
could regain access, until the producer reconciles or explicitly clears it. Count these markers
toward the same limits.
Never retain a private document just to prevent fallback.

Use durable, idempotent cleanup for deletion. Recheck eligibility after
writing and sweep orphaned records to cover a crash between a racing
write and cleanup. Delete conditionally against the observed revision.
Apply message erasure deadlines to obsolete message content. Do not retain
superseded runtime views for edit history or reports. Treat backups as
sensitive. Update the runtime inventory and backup tests with the first
storage implementation.

## Consequences

The [implementation](https://github.com/chattocorp/chatto/issues/4271)
must cover these failure sequences before rollout.

| Test                                                                         | Required outcome                                                       |
| ---------------------------------------------------------------------------- | ---------------------------------------------------------------------- |
| Crash after post, retry after clear, concurrent writes on two replicas       | One message, no resurrected initial form, conflicting writes rejected  |
| Alice votes through an echo, Bob opens the thread                            | One poll, Bob receives neither results nor Alice's personal notice     |
| Shared update, personal clear, late read or repeated click                   | Current effective view wins, stale actions fail, one vote per voter    |
| Disconnect, cursor resume, server restart, replay without KV, backup restore | Recover authorized current views or show fallback until reconciliation |
| Revocation, ownership change, deletion racing a write, key erasure           | No further unauthorized delivery, orphan cleanup survives restart      |
| Oversized update, unsupported schema, older client                           | No partial render or overwrite, ordinary text remains readable         |

Keep public changes additive under ADR-045. A client or server without
GenUI support must never silently claim that it published interactive UI.
