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

A human or bot author can attach one GenUI instance at posting time or later.
Use the original message event ID to locate the attachment. Resolve an echo to its original
reply. The echo has no independent attachment or producer. The original
author account owns publication across key rotation. Derive the account
from authentication. The producer read exposes only the opaque revision
and availability. Even the author uses the ordinary reader API to see
their own effective view. A bot owner, moderator
or holder of another bot's key cannot publish as that account.

| Data                                       | Authority and retention                                             | Recovery                                                                               |
| ------------------------------------------ | ------------------------------------------------------------------- | -------------------------------------------------------------------------------------- |
| Ordinary message and optional text         | Ordinary post and encrypted body in EVT                             | Replay restores the message alone.                                                     |
| Initial shared document                    | First version of the runtime view                                   | Replacement discards it. Never replay it as a default.                                 |
| Shared view and personal overrides         | One encrypted latest snapshot per original message in RUNTIME_STATE | Reload and restart read the current snapshot. EVT alone cannot rebuild it.             |
| Change notices and action delivery         | Transient, without EVT history                                      | Fetch current state after reconnect. Do not replay clicks.                             |
| Votes, duplicate handling and poll closure | Bot-owned application state                                         | The bot decides what it can recover. A rendered tally cannot restore individual votes. |

This follows ADR-036 and ADR-090. A durable encrypted document in the
message body would either preserve stale controls or require a body edit
per render. A volatile cache would require a running producer to render
after every restart. File-backed latest values let readers see retained
results while the bot is offline.

### Discover UI from runtime state

Keep GenUI entirely out of EVT and its projection snapshots. The existence of
the runtime key indicates UI presence, even if the snapshot is unreadable or
all audiences are cleared. Every replica watches `message_ui.>` with metadata
only. Build a set of keys before serving reads. On resync keep the old set
until the replacement is complete, then swap it in. Apply puts and deletes
in order. Hydrate `Message.has_ui` from the original message's key. Never
use the index to authorize a request or select a view. Ordinary message and
encryption key operations retain their existing events.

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

1. For a later attachment, require a readable original
   and an absent key. Require at least one replacement. An authorized author
   can attach again after removal, regardless of message age. Text editing
   rules stay unchanged. Validate any text, the document and grants.
   Bind the initial document to the message retry fingerprint (ADR-117).
2. Commit the ordinary message first. Only the original successful append may
   create the initial snapshot. A retry returns the canonical identity
   and current availability. It never writes the first document again.
   A crash between commits leaves an ordinary message, possibly empty.
   A failed publication read also returns unavailable without a revision.
   Check current publication metadata before recovery. A retry after removal
   must not restore the original UI.
3. Replace or clear one or more audiences in a single update. Poll Bot can
   update all voters together. Read the current snapshot from
   the leader. Require the producer's expected revision and use KV
   compare-and-set. On conflict, refresh and recompute from current bot
   state. Do not retry an obsolete render against a newer revision.
4. Keep an empty snapshot after clearing the final view. Clearing a
   personal view exposes the current shared view. Clearing the shared
   view preserves personal views. Removal deletes the key conditionally. A stale update
   cannot recreate it. No marker survives deletion.

Use `CreateMessage` for an initial shared document. Use `SetMessageUI`
without an expected revision to attach later or restore a missing snapshot.
For an existing record, `GetMessageUIPublication` returns the revision and
availability to the author. Bind the revision to the key, encrypted bytes and
availability. Recovery of an unreadable record requires its unavailable
revision and a complete replacement. An incremental write cannot silently
drop unreadable personal views. The author or a moderator with
`message.manage` can detach the UI with `DeleteMessageUI`.
Readers use `GetMessageUI` or `BatchGetMessageUIs` for up to 20 messages.
Return the attachment's opaque `instance_id` alongside the effective view.
Generate the ID in the encrypted snapshot on first attachment. Preserve it
across shared and personal replacements, even when all views are cleared.
Reattachment and recovery from an unreadable snapshot start new instances.
A publication revision
would disclose other viewers' activity.

Give every snapshot a fresh opaque revision and each replaced view a fresh
opaque ID. Bind a click to the canonical message, effective view ID and
action ID. A change to Alice's view must not invalidate Bob's unchanged
button. When a clear exposes a previous shared form, store a fresh ID
for that viewer in place of the personal document. Use it as that viewer's
effective ID for the shared form. Count the marker toward both limits.
Discard it when the shared view changes or disappears. The new shared ID
then invalidates all previous clicks. A clear without a shared view needs
no such marker.
Never compare IDs numerically.

### Access, delivery and recovery

Apply current message access, membership, history and thread rules to the
original and the requested context. Check these on publication, targeting,
reads, subscriptions, delivery and actions. Targeting grants no access. Check membership and visibility before adding a personal view. An author may refresh or clear an existing override after its reader leaves. It stays inaccessible until access returns.
Require scoped `genui.publish` for humans and bots. Bots also need an
explicit grant within the owner's current authority. Posting also requires the ordinary post grants.
Only publishers need the explicit GenUI grant (ADR-113). A reader who can
access the message can submit an enabled action in an active room.
Suspend delivery and actions on lost producer authority.

Resolve the effective view on the server. Never send the map to a client.
Read after timeline selection, outside the projection barrier. After the
conditional write commits, the writer sends content-free `live.sync`
invalidations (ADR-012 and ADR-091). Notify only each affected reader
of a personal update. Presence changes reach all authorized readers, even
when the first document is personal. A shared change can invalidate all authorized readers.
The `presence_changed` flag asks clients to refresh the message as well as
the view. Writers on different replicas can send notices out of order.
Read current state before treating UI as removed. Keep each view ID and
its document together in the API, interaction event and stored shared view.
If the writer crashes before sending, displays can remain stale until the
next notice, reload, reconnect or rejected click. Revalidate at dispatch
even if no notice arrived. Refresh timeline presence and mounted
views after reconnect, including cursor resume. Discard reads started
before a newer invalidation or session change. Purge client state on access
loss. Exclude views from search, previews, notifications and shared caches.

### Deliver a click to the author

`SubmitMessageUIAction` accepts a room, original or echo ID, effective view
ID, action ID and fresh UUID per activation. Authenticate the actor. Resolve
the original, its author and the reader's current document. Reject stale,
missing or disabled controls. Rate-limit the actor before loading the view
and limit valid submissions per author. Read `action.data` only from
the stored view.

Derive an opaque interaction ID with a server HMAC over the actor, UUID,
room, original message, view and action. An exact retry on another replica
gets the same ID while the server secret is unchanged. Each attempt repeats
validation and can publish again. Changing any bound field changes the ID.
Keep no claim or click history. Applications deduplicate by ID and enforce
their own rules for distinct clicks.

Send a cursorless `MessageUIInteractionRequested` event to the author's
authorized realtime sessions, including human accounts. The envelope carries
the actor and time. Include the action data and exact accepted view so an
application can reconstruct the context even after a replacement. This sends
up to 32 KiB of document plus action data in plaintext inside the trusted
NATS Core transport. Submissions can add 32 KiB of field names and values. Limit the recipient
burst to 20 events to fit the 2 MiB session queue. Never log the payload. Keep it out of EVT, notifications,
search and webhooks. Recheck both accounts' access, the original attachment,
the active room and publication authority at delivery. Dispatch determines
which view was valid. A subsequent replacement cannot change the event.

Publication is best effort. There is no readiness check, application
acknowledgement, offline queue or replay. A successful RPC can reach zero
listeners. Timeouts leave the outcome unknown. Never retry automatically
or transfer a click to another view. Retained controls can still be clicked
after restart. Applications must reject actions they cannot safely handle.

### Form state and submission

This decision covers [the draft v1 contract](../../schema/genui/v1/README.md#forms)
and [form state](https://github.com/chattocorp/chatto/issues/4320).
Require `genui` for publication. This capability covers [server delivery](https://github.com/chattocorp/chatto/issues/4321),
[client support](https://github.com/chattocorp/chatto/issues/4322) and
[rendering](https://github.com/chattocorp/chatto/issues/4323) together.
Reject the complete document on an unsupported runtime. An older client
must never turn a submission into a click without values.

Keep three kinds of data separate.

- **Published document.** Defaults, labels and field errors follow the
  existing encrypted view and audience rules. They can survive a restart.
  Never copy submitted text into a setup view or quote it in an error.
- **Local edits.** Keep a bounded, in-memory draft store in `@chatto/client`
  outside the lifetime of a mounted view. Key each field by server, account,
  original message, instance ID, form ID and field name. Echoes share this state.
  Never persist edits, synchronize them between devices or transmit keystrokes.
  Retain at most 32 inactive messages per session. Evict the oldest first. Clear all drafts at
  session end, account change or privacy reset.
- **Submitted values.** Only an explicit submission sends values. Send the
  complete set of enabled fields from one form, separate from `action.data`.
  A submission discloses entries to **all authorized
  sessions of the author**. Use the same best-effort realtime path and
  access checks as a click. Values travel in plaintext inside trusted NATS
  Core. Keep them out of EVT, `RUNTIME_STATE`, logs, notices, webhooks,
  notifications and search. The receiving application controls subsequent use.

Reconcile fields only against a complete, authorized replacement with the same
nonempty instance ID. This also applies after a missed or delayed presence notice.
Producers must change the form ID to start a new task within the same instance. Use the
latest default for untouched fields. Once edited, keep a field's text even
if the user clears it, restores its default or submits it. A smaller maximum
shows an error without truncation. Discard a removed field or a field whose
type changes. Keep choice IDs stable across display changes. Discard a
choice edit if the replacement no longer offers the selected ID or
makes an empty selection invalid. Use the replacement default in that case.
Discard the whole form when its ID changes or it disappears.
Clear message drafts on removal, retraction or confirmed loss of access.
Hide drafts while authority is uncertain. Loading, transient errors and
ordinary reconnects do not establish removal.

At dispatch, derive the form and submit flag from the enabled button
in the current effective document. Reject a missing submission on a submit
button and any submission on an ordinary action. Treat values as untrusted.
Apply all field constraints on the server. An ordinary Add option action sends no values.
Bind the form ID and exact values to the interaction ID in a separate
domain. Sort fields by ASCII name. Append the form ID and alternating names and
values to the existing JSON array of strings before hashing. Retain the existing identity calculation for ordinary clicks.
Never merge a submission with a previous one. After a stale or uncertain
result, require a fresh user action.

### Recovery

Ordinary cache loss triggers an authorized read. A missing key means no UI. Loss and
explicit removal are indistinguishable. Return NOT_FOUND and do not restore
a missing view automatically. An unreadable record is unavailable. Only an authorized producer can explicitly
recover by publishing a complete, reconciled snapshot with new identities,
conditional on the observed state. If required keys or votes are lost,
leave the UI unavailable. Never use an old snapshot as proof of authority.

### Privacy and cleanup

A message may contain only UI. Keep its encrypted empty body and content
version. A live attachment counts as content even after a blank edit.
Never extract a fallback from a shared or personal document. Older clients
can interpret a UI-only message as deleted. Recommend ordinary text for
search, notifications and compatibility. Removal leaves the ordinary
message. If no content remains, use the existing empty-message presentation.

Views have no independent expiry. A text edit keeps the instance.
Retraction, attachment removal, room deletion, bot deletion or key erasure
immediately stops access to affected content. Loss of membership or read
access stops delivery and evicts the client copy. Keep the encrypted override
until the bot clears it or the message is removed. Recheck access on return.
This avoids scanning every encrypted record when a user leaves.

Account deletion blocks reads immediately. At the account's erasure deadline,
shredding the viewer's key makes the private document unreadable without
a retained copy of that key. Backups made with `--include-keys` can still
contain the keys needed to read the view. Drop the deleted account's entry
on the next snapshot write or on message cleanup. Never reuse a deleted account identity.

Use the durable deletion facts for idempotent cleanup at startup and every 15 minutes. Explicit removal also deletes the snapshot immediately. Recheck eligibility after
writing and sweep orphaned records to cover a crash between a racing
write and cleanup. Delete conditionally against the observed revision.
Apply message erasure deadlines to obsolete message content. Do not retain
superseded runtime views for edit history or reports. Treat backups as
sensitive. Update the runtime inventory and backup tests with the first
storage implementation.

## Consequences

The [message API](https://github.com/chattocorp/chatto/issues/4272) and
[action delivery](https://github.com/chattocorp/chatto/issues/4273)
must cover these failure sequences before rollout.

| Test                                                                         | Required outcome                                                       |
| ---------------------------------------------------------------------------- | ---------------------------------------------------------------------- |
| Crash after post, retry after clear, concurrent writes on two replicas       | One message, no resurrected initial form, conflicting writes rejected  |
| Alice votes through an echo, Bob opens the thread                            | One poll, Bob receives neither results nor Alice's personal notice     |
| Shared update, personal clear, late read or repeated click                   | Current effective view wins, stale actions fail, one vote per voter    |
| Disconnect, cursor resume, server restart, replay without KV, backup restore | Recover authorized current views or show fallback until reconciliation |
| Revocation, ownership change, deletion racing a write, key erasure           | No further unauthorized delivery, orphan cleanup survives restart      |
| Oversized update, unsupported schema, older client                           | No partial render or overwrite, any ordinary text remains readable     |

Keep public changes additive under ADR-045. A client or server without
GenUI support must never silently claim that it published interactive UI.

## Related

- [GenUI identity, audience and retention](https://github.com/chattocorp/chatto/issues/4271)
- [Runtime storage](ADR-036-runtime-state-kv-boundary.md), [timeline reads](ADR-090-hydrate-room-timeline-payloads-from-evt.md), [post retries](ADR-117-message-post-idempotency.md)
