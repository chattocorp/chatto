# Runtime State Inventory

This file lists the key families of the Chatto server's key-value buckets and
Object Stores, and its process-local runtime state.

Key files: [`cli/internal/core/storage.go`](../../cli/internal/core/storage.go),
[`cli/internal/core/runtime_token_keys.go`](../../cli/internal/core/runtime_token_keys.go)
(HMAC-derived keys), [`cli/internal/kms/builtin.go`](../../cli/internal/kms/builtin.go),
and [`cli/internal/lease/lease.go`](../../cli/internal/lease/lease.go).
Protobuf records are in
[`runtime_state/v1`](../../proto/chatto/core/runtime_state/v1),
[`key_material/v1`](../../proto/chatto/core/key_material/v1), and
[`cache_state/v1`](../../proto/chatto/core/cache_state/v1).

Related decisions: [ADR-007](../adr/ADR-007-per-user-encryption-with-crypto-shredding.md),
[ADR-036](../adr/ADR-036-runtime-state-kv-boundary.md),
[ADR-079](../adr/ADR-079-renewable-bearer-sessions.md),
[ADR-081](../adr/ADR-081-explicit-expiry-for-mutable-runtime-credentials.md),
[ADR-114](../adr/ADR-114-jetstream-storage-conventions.md),
[ADR-117](../adr/ADR-117-message-post-idempotency.md),
[ADR-127](../adr/ADR-127-bounded-staleness-for-credential-validation.md),
[ADR-128](../adr/ADR-128-remote-image-proxy.md), and
[ADR-131](../adr/ADR-131-shared-rate-limiter.md).

Bucket storage and backup policy are in the
[NATS resource inventory](nats-resources.md). `{hmac}` is an HMAC of the raw
token with `[core].secret_key`; RUNTIME_STATE stores no raw token.

## RUNTIME_STATE keys

Format: key, encoding, TTL, then contents.

- `message_ui.{roomId}.{messageId}`, `MessageUIEnvelope`, no TTL.
  The original author's encrypted snapshot holds shared UI and up to 128
  overrides or clear markers. Each personal document also uses the viewer's
  message key. Limit the encoded value to 256 KiB. See [ADR-139](../adr/ADR-139-message-genui-latest-views.md).

Read state and notifications:

- `read.room.{userId}.{roomId}`: raw event ID, no TTL. Individual room read position;
  empty means joined with nothing read.
- `read.thread.{userId}.{roomId}.{threadRootEventId}`: raw event ID, no TTL.
  Latest individual thread read.
- [`read.thread.{userId}.{roomId}.all`](../../cli/internal/core/read_markers.go):
  raw event ID, no TTL. Shared read position for the room and all its threads.
- [`read.thread.{userId}.all.all`](../../cli/internal/core/read_markers.go):
  raw event ID, no TTL. Shared position for all rooms and threads on the server.
- `notification_read_boundary.{userId}.{roomId}[.{threadRootEventId}]`: big-endian
  message EVT sequence and a legacy word, 90 days after the latest update. The
  [`.all` suffix](../../cli/internal/core/notification_boundary_index.go) covers the room and all its threads.
  The `.all.all` suffix covers all rooms and threads on the server.

Presence and push:

- `presence.{userId}`: protobuf `PresencePreference`, no TTL. Private
  availability choice ([FDR-011](../fdr/FDR-011-user-presence.md)).
- `push_subscription.{userId}.{endpointHash}`: protobuf `PushSubscription`,
  no KV TTL. Reads reject and delete a record 180 days after its latest save.
- `push_endpoint_owner.{sha256(endpoint)}`: JSON, no TTL. Active owner and
  subscription revision of one endpoint.

Credentials and sessions (auth-generation validation in
[`auth_generation.go`](../../cli/internal/core/auth_generation.go); global revocation
in [`sessions.go`](../../cli/internal/core/sessions.go), [FDR-023](../fdr/FDR-023-authentication-and-sessions.md)):

- `session.{hmac}`: JSON, explicit expiry. First-party cookie session or
  bearer access credential (ADR-079, ADR-081).
- `renewable_session.{hmac}`: JSON, explicit expiry. Renewable bearer session
  authority (ADR-079).
- `oauth_authorize.{hmac}`: JSON, 15 minutes. Pending OAuth authorization
  request.
- `grant.{hmac}`: JSON, 5 minutes. OAuth authorization code.
- `credential_usage.bot.{botId}`: protobuf `CredentialUsageState`, no TTL.
  Approximate last use of each bot credential.

Account workflows:

- `email_otp.{hmac(subject)}.{hmac(code)}`: JSON, `auth.email_otp.ttl`
  (default 30 minutes). One registration or verification code.
- `email_otp.{hmac(subject)}.challenge`: JSON, same TTL. Attempt and issue
  counters.
- `registration_completion.{hmac}`: JSON, 15 minutes.
- `password_reset.{hmac}`: JSON with the verified email event ID on new links, 1 hour.
- `password_reset_request.{hmac(userId)}`: reservation, 5 minutes.
- `account_deletion_token.{hmac}`: JSON, 15 minutes.
- `external_identity_create.{hmac}`: JSON, 15 minutes. Pending account
  creation from an external identity.
- `external_identity_link.{hmac}`: JSON, 15 minutes. Pending link
  confirmation; current servers read but do not write it.
- `external_identity_link_start.{hmac}`: JSON, 15 minutes. One-time browser
  handoff.
- `email_delivery.{opaqueId}`: protobuf `SealedEmailDelivery`; expires with
  its code or link ([`email_jobs.go`](../../cli/internal/core/email_jobs.go)).

Messages, assets, and previews:

- `message_post.{actorId}.{uuid}`: protobuf `MessagePostClaim`, 30 minutes
  (ADR-117).
- `message_import.{systemActorId}.{uuid}`: protobuf `MessagePostClaim`,
  30 minutes. Operator historical import claim.
- `asset_upload.{uploadId}`: JSON, 15 minutes after the last committed chunk
  while open, 24 hours when complete. A direct upload to S3 has a fixed expiry
  24 hours after its creation while open (ADR-138). JetStream expires each
  session by key. Completed sessions no longer need the temporary chunk keys.
- [`legacy_upload_chunks_cleaned`](../../cli/internal/core/asset_uploads_legacy.go):
  empty completion marker, no expiry (ADR-021).
- `link_preview.{urlHash}`: protobuf `CachedLinkPreview`, 24 hours (1 hour
  after a failed fetch).
- `link_preview_token.{hmac}`: JSON, 30 minutes. Composer link-preview token.
- `remote_image_failure.{hmac(sourceUrl)}`: empty marker, 5 minutes (ADR-128).

Keys and other records:

- `dek.{id}`: protobuf `UserDataEncryptionKey`, no TTL. Wrapped app DEK; the
  key is the content-key ref.
- `atproto_signing_key.{sha256(origin)}`: protobuf `ATProtoSigningKey`, no
  TTL. Wrapped AT Protocol client signing key.
- `projection_snapshot_pointer.{opaqueLocator}`: encrypted pointer, no TTL.
  Current and previous snapshot generations of one projection contract.
- `call_role_selection.{ref}`: protobuf `CallRoleSelection`, remaining Shield
  Mode activation time. Roles selected for one call token.

## MEMORY_CACHE keys

- [`push_rejected.{recipientHmac}.{occurrenceHmac}.{revisionHmac}`](../../cli/internal/core/push.go): empty value, TTL until the alert deadline. HTTP 401 or 403 for one subscription revision.
- `rate_limit.{bucket}.{hmac}`: 8-byte GCRA timestamp, TTL until the key is
  idle. Shared rate-limit state
  ([`rate_limits.go`](../../cli/internal/core/rate_limits.go), ADR-131).
- `presence.{userId}`: protobuf `UserPresence`, 60 seconds. Live status.
- `lease.{name}`: JSON lease. Names: `livekit_reconciler`, `asset-upload-cleanup`,
  `projection-snapshot-threads`, `projection-snapshot-expiry`,
  `push-subscription-deletion-reconcile`. The push cleanup lease expires after
  one minute during a scan. A successful scan extends it to one hour. All
  replicas skip the next scan until this key expires.
- `livekit.reconciliation.list_failures`: consecutive LiveKit listing failure
  counter.
- `neighborhood.directory`: protobuf `NeighborhoodDirectory`, no TTL. Latest
  Neighborhood discovery result.
- `neighborhood.refresh_claim`: empty value, TTL 20 minutes. One replica holds
  it while it runs a discovery pass.

## ENCRYPTION_KEYS keys

- `root.storage`: immutable Protobuf `StorageKey` for file protection (ADR-142).
  New KEK and call records then use the protected form of `UserKeyEncryptionKey`.
- `kek.{keyId}`: protobuf `UserKeyEncryptionKey`. Per-user or per-case KEK; the key is
  the KMS key ref.
- `user.{userId}`: raw 32-byte legacy per-user key for message bodies written
  before envelope encryption (`kms.LegacyUserKeyRef`).
- `call.e2ee.{callId}`: protobuf `UserKeyEncryptionKey` with the LiveKit E2EE
  key of one call; shredded after `CallEndedEvent`.

## Object Store keys

`ASSET_CACHE` (`{paramsHash}` is the first 16 hex characters of the SHA-256 of
`{width}x{height}_{fit}`):

- `attachment-stable-v3.{attachmentId}.{paramsHash}`: attachment derivative.
- `server.{assetId}.{paramsHash}`: server asset transform.
- `remote_image.{sourceSha256}-{generation}.{paramsHash}`: remote image in one
  preset (ADR-128).
- `neighborhood_image.{sha256}`: written by older versions; expires with the
  TTL.

`PROJECTION_SNAPSHOTS` (same logical key in S3):

- `internal/projection-snapshots/{projection}/{contract}/objects/{opaqueEpoch}/{generationId}`:
  encrypted, compressed snapshot generation.

`SERVER_ASSETS`:

- `public/{assetId}`: public avatars, server branding, and link-preview
  images and media. Link-preview IDs are keyed hashes of the content.
- `{assetId}`: private attachment binaries and historical flat-key public
  assets.
- `asset-upload.{uploadId}.{offset:020}.{chunkId}`: legacy upload chunk.

`UPLOAD_CHUNKS`:

- `upload_chunk.{uploadId}.{offset:020}.{chunkId}`: temporary chunk, 75 minutes
  ([`asset_uploads.go`](../../cli/internal/core/asset_uploads.go), ADR-021).

S3 asset keys (`path_prefix` applies only at the S3 boundary):

- `attachments/{assetId}`: attachment originals and derivatives.
- `instance/{assetId}`: avatars, server branding, and link-preview images and
  media.

## Process-local state

Each process keeps this state in memory. It is not shared between replicas
and is empty after a restart.

- Auth generation check window: recent strict auth-generation checks per user,
  and the last replica proof
  ([`auth_generation_window.go`](../../cli/internal/core/auth_generation_window.go),
  ADR-127).
- LiveKit webhook diagnostics: times of the last accepted and the last
  rejected webhook.
- Local rate limits: GCRA state per HMAC key, such as the authentication
  allowance of a client network, and the cache of shared rate-limit state
  ([`rate_limits.go`](../../cli/internal/core/rate_limits.go), ADR-131).
