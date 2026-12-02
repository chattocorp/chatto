# ADR-011: Store Profile Pictures in a NATS Object Store

**Status:** Accepted

**Date:** 2026-12-02

## Context

Relying parties show a picture for each person. OpenID Connect has a standard
`picture` claim in the `profile` scope for this purpose. Chatto already reads
this claim: when it creates an account or matches a first sign-in without an
avatar, the Chatto server fetches the image, re-encodes it, and stores its own
copy. It does not keep the URL.

[FDR-011](../fdr/FDR-011-account-profile.md) excluded avatars from the Authling
profile. [ADR-007](ADR-007-limit-authling-to-identity-provider.md) limits
Authling to state that establishes, authenticates, or represents identities.
One picture that represents the person is identity data of the same kind as
`name` and `preferred_username`. It is not application data.

Authling has no blob storage. Its only storage dependency is its own NATS
account ([ADR-001](ADR-001-event-sourced-nats-architecture.md)). Chatto
supports an optional S3 backend for assets (root ADR-021), because message
attachments can grow to terabytes. Profile pictures grow by a small, fixed
amount for each account:

| Accounts with a picture | Stored data at about 40 KB each | With three replicas |
| --- | --- | --- |
| 10,000 | 0.4 GB | 1.2 GB |
| 100,000 | 4 GB | 12 GB |
| 1,000,000 | 40 GB | 120 GB |

## Decision

### One picture as an identity claim

An account can have one profile picture. Authling publishes it as the
standard `picture` claim with the `profile` scope. Authling does not store
picture history, more than one size, or other media.

Authling processes each upload on the server:

- It accepts JPEG, PNG, and WebP files up to a configured size limit.
- It reads the image dimensions before it decodes the image and rejects images
  that are too large. This prevents decompression bombs.
- It crops the image to a centered square, scales it to at most 512 × 512
  pixels, and encodes it again. The new encoding removes all metadata, such as
  EXIF location data.

Relying parties make smaller sizes themselves.

### NATS object store as the only backend

Authling stores pictures in the `AUTHLING_PROFILE_PICTURES` object store in
its own NATS account. Authling does not support S3 or other storage for
pictures. The operator can set a maximum size for the object store.

Each picture is encrypted before Authling writes it, with the data key that
protects the account profile and an authenticated context for pictures
([ADR-002](ADR-002-hierarchical-keys-and-cryptographic-erasure.md)). The
object name is a random opaque picture ID. It contains no account ID and no
personal data.

### Events and storage references

An event on the account subject records each new or removed picture. The event
uses account-subject optimistic concurrency control. Save profile appends the
name event and the picture event in one atomic batch, so a save applies
completely or not at all. Only the first entry carries the subject guard. It contains the picture
ID and a storage location. The location is a protobuf `oneof` with one NATS
variant. Reads use the location that the event records. They do not try one
backend after another.

Authling writes the encrypted object before it appends the event. If the
append fails, Authling deletes the object. After the event commits, a durable
job on `AUTHLING_JOBS` deletes the replaced object. Account deletion also
deletes the current object with a durable job.

### Serving

`GET /pictures/<picture-id>` returns the decrypted image without
authentication. Each change creates a new picture ID, so responses are
immutable and caches can keep them. After a removal, a replacement, or account
deletion, the URL returns 404.

## Consequences

- Authling keeps one storage dependency. Small and large deployments use the
  same configuration.
- All Authling state is in one NATS account. Operators do not have to keep a
  second storage system consistent with the event history.
- Account deletion makes a picture unreadable through key destruction and
  removes the object through a durable job.
- Disk use grows by about 120 KB for each account with a picture, at three
  replicas. The object store size limit and a storage metric let operators see
  and limit this growth.
- S3 support can be added later without a data migration: new uploads would
  use a new `oneof` variant, and existing pictures would stay in NATS. This
  change needs a new ADR.
- Anyone with a picture URL can see the picture. The ID cannot be guessed, but
  a relying party or a person can share the URL. Pictures are therefore public
  data, and the consent screen must disclose the picture.
- A hosted instance, such as chatto.id, serves user images from its own domain.
  Administrators need a way to remove a picture before the feature ships.
- Relying parties that copy the picture, such as Chatto, do not receive later
  changes. This is the relying party's decision.
- Authling decodes untrusted images. The decoder limits, size limits, and an
  upload rate limit for each account are security requirements and need
  adversarial tests.

## Related

- [ADR-001: Build Authling on an Event-Sourced NATS Architecture](ADR-001-event-sourced-nats-architecture.md)
- [ADR-002: Protect User Data with Hierarchical Keys and Cryptographic Erasure](ADR-002-hierarchical-keys-and-cryptographic-erasure.md)
- [ADR-007: Limit Authling to Identity-Provider State](ADR-007-limit-authling-to-identity-provider.md)
- [FDR-011: Account Profile](../fdr/FDR-011-account-profile.md)
- [Root ADR-021: Dual Asset Storage](../../../docs/adr/ADR-021-dual-asset-storage.md)
