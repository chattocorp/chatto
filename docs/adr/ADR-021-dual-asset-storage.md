# ADR-021: Dual Asset Storage — NATS ObjectStore Default, S3 Optional

**Date:** 2026-03-01

## Context

Chatto stores binary assets: user avatars, space icons, and message attachments. The storage backend must work out of the box for small self-hosted instances but scale for larger deployments with terabytes of files.

The options are:

- **S3-only**: Simple, scalable, well-understood. But requires operators to provision an S3-compatible service, breaking the zero-dependency self-hosted goal.
- **NATS ObjectStore only**: Uses the existing NATS infrastructure, no external dependencies. But NATS isn't optimized for large blob storage and operators have no escape hatch.
- **Local filesystem**: Fast, simple. But not portable across processes in a clustered deployment.
- **Default to NATS, optional S3**: Zero dependencies for small instances, scalable storage for large ones.

## Decision

Support two storage backends with NATS ObjectStore as the default:

- **NATS ObjectStore** (default): Assets stored in JetStream-backed object store buckets. Works out of the box with zero configuration.
- **S3-compatible storage** (optional): When configured, new uploads go to S3. Existing NATS-stored assets continue to be served from NATS.

Each legacy `Attachment` carries a `DeprecatedAsset` field, and each EVT `Asset` inlines the same storage choices — either `NATSAsset{key}` or `S3Asset{key, bucket}` — populated at upload time. Retrieval reads the storage pointer off the proto and goes directly to the indicated backend. The backend choice is per-asset, not per-deployment, so a host that switches from NATS to S3 can serve both eras side by side without any migration step.

### Temporary upload chunks

Chatto stores the chunks that it receives in the replicated, file-backed
`UPLOAD_CHUNKS` Object Store. This applies to both storage backends.
Direct S3 uploads bypass this store ([ADR-138](ADR-138-direct-uploads-to-object-storage.md)).
Backups exclude `UPLOAD_CHUNKS`. Replication protects active transfers
when a process stops. The archive needs only completed files, including
files that no message uses yet.

After restoring `RUNTIME_STATE` and the object stores, `chatto restore`
checks the chunk keys of open uploads. It removes a session if its record
cannot be decoded or a chunk is missing. This check also covers archives
with legacy chunks in `SERVER_ASSETS`. It leaves direct uploads and completed
sessions unchanged.
If restore skips the runtime bucket, it also skips this check.

JetStream expires each session by key and reclaims temporary chunks after
75 minutes. Routine cleanup checks only the index of pending assets.
It does not list sessions or stored objects.

Each append must start at the committed offset. The session therefore
lists chunks in byte order. Each committed chunk extends the session by
15 minutes. On the first append after 45 minutes, Chatto copies the existing
chunks to fresh keys in the same order.
It replaces the session at the expected revision before deleting old keys.
A missing acknowledgement leaves the new bytes available until they expire.
On completion, Chatto saves the asset ID and clears the chunk list and
renewal deadline in the same update. Only then does it delete the chunks.

The append request must have time and space to copy the committed bytes.
With large upload limits and slow storage, the request can time out.
Each retry starts a new copy. JetStream expires the partial copies.

Earlier servers wrote `asset-upload.` keys in `SERVER_ASSETS`. A new server
can finish or cancel these sessions and moves the chunks on the next append.
Earlier servers cannot assemble chunks from the new store. A completion on
such a replica can be retried on an upgraded server.

The cleanup lease holder checks for abandoned legacy chunks once after
boot. An empty store needs no inventory. Otherwise, the check starts at
least 75 minutes after the server creates `UPLOAD_CHUNKS`, to allow older
replicas to stop writing. It reads object metadata and keeps only legacy
chunk names with matching upload headers. It waits until the newest chunk
of an upload is at least 75 minutes old and the session is no longer open.

The lease holder records completion in `RUNTIME_STATE` only after a complete
inventory and successful cleanup. An interrupted migration can run again.
It retries deletion markers written since the migration became eligible
because JetStream can record a deletion before it purges the bytes.
After completion, a rollback that writes new legacy chunks is outside the
scope of this migration.

## Consequences

- **Zero-dependency default**: Small instances run entirely on embedded NATS. No S3 bucket to provision, no IAM credentials to configure.
- **Gradual migration path**: Operators can enable S3 at any time. New uploads go to S3; old assets remain in NATS. No downtime, no bulk migration required.
- **No backend probing on retrieval**: Each `Attachment` records its backend on `Storage` at upload time. The HTTP handler reads it directly and goes to the right place, no NATS-then-S3 fallthrough. Switching backends doesn't trigger any extra lookups.
- **Deletion follows `Storage`**: `DeleteAttachmentFromStorage(*Attachment)` branches on the Storage type and deletes from exactly one backend. The proto knows where its bytes live.
- **NATS storage limits matter for NATS-only deployments**: Large instances using NATS-only storage will eventually hit practical limits (disk space, stream size). The S3 option is the escape hatch for this.
- **Pre-ADR-030-Phase-4 S3 keys live at `spaces/{server|DM}/attachments/{id}`** instead of the current `attachments/{id}` layout. Their full key is preserved on `Attachment.Storage.S3.Key`, so we read them at exactly that path — no kind-segment probing needed.
