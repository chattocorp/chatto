---
title: Encryption and real deletion
summary: How keys for each user protect message text and personal data, and how account deletion destroys those keys.
icon: icon-[lucide--key-round]
---

Chatto encrypts message text and personal data with keys that belong to one user. The server holds these keys and decrypts the data for readers who are permitted to see it.

Account deletion starts the destruction of the keys of that user. The operator can delay this step. After destruction, the encrypted bytes stay in the log, but no one can read them. This method is named crypto-shredding (ADR-007).

The log of facts is append-only, and the messages of one user are in many rooms. A search for each message would be slow, and copies could stay in a backup or on a replica (ADR-007).

One small key is easy to find and to destroy. Without the key, the encrypted data is permanently unreadable. The result is the same as deletion, and it also applies to each copy of the data.

## Two levels of keys, and where Chatto keeps them

Chatto uses two types of key (ADR-007):

- A data encryption key (DEK) encrypts the data. Each user has one DEK for message text and a different DEK for personal data.
- A key encryption key (KEK) encrypts the DEKs. This operation is named wrapping. Each user has their own KEK.

```text
KEK of the user      in ENCRYPTION_KEYS
  wraps
DEKs of the user     wrapped records in RUNTIME_STATE
  encrypt
message text, login, display name, verified email
```

Both stores are key-value buckets: a JetStream store that keeps the latest value for each key. The log records only that a DEK exists and which KEK wraps it. It never contains key material.

Core and standalone search use the same function to select their key providers (ADR-141). Each process runs the built-in key management service (KMS). It keeps KEKs in `ENCRYPTION_KEYS`.

Operators can mount a separate root key file (ADR-142). The file key protects one storage key in the bucket. That storage key protects each new KEK and call key. Existing keys stay as they were. Core and search keep the storage key in memory until they stop.

The key wrapper can create a KEK, check that it exists, wrap a DEK, unwrap a DEK, and shred a KEK. It uses an opaque reference for each new KEK. To read messages from before Chatto used DEKs, both processes use a separate interface that returns the original user key.

A shared key for all users would not work. The deletion of one account would then affect the data of all other users (FDR-018).

The `chatto backup` command does not copy `ENCRYPTION_KEYS` (ADR-007). A backup contains the encrypted data and the wrapped DEKs, but not the KEKs that unwrap them.

Once Chatto destroys the keys, a standard backup cannot bring back the messages of that user. The key is not in the archive.

This rule has a cost. If the server loses a KEK by accident, the data of that user is lost. The operator must protect this bucket as critical data. The backup command has an `--include-keys` flag for an archive that must contain the keys. Such an archive is sensitive. With file protection, recovery also requires the original root key file.

## What the ciphertext is bound to

Chatto encrypts with XChaCha20-Poly1305, a cipher that also detects each change to the encrypted data. Such a cipher can also authenticate extra data that is not secret.

For a message body, this extra data is the message event ID, the body event ID, the room ID, the author ID, and the number of the DEK (ADR-007). If someone copies the ciphertext into a different message or a different room, decryption fails.

Personal data uses the same method. The log stores the login, the display name, and the verified email of a user only in encrypted form. A projection keeps the encrypted values and decrypts a display name only while it answers a read.

The basic operations are in a shared module, `pkg/datacrypto`: key generation, encryption, decryption, and key wrapping (ADR-060). The module does not know about users or messages. Chatto supplies the extra data and owns the key hierarchy.

## Deleting an account

Account deletion cannot be undone, so the user must type a confirmation first (FDR-018). Then the server does these steps (ADR-007):

1. It appends a `UserKeyShreddingRequestedEvent` fact for the user. If the server cannot store this fact, the deletion stops and nothing is destroyed.
2. All projections treat this fact as the privacy boundary. The profile, the login data, the search data, and the messages of the user become unavailable immediately.
3. When the deadline arrives, the server shreds each KEK of the user. Only then does it delete the wrapped DEK records.
4. It appends a `UserKeyShreddedEvent` fact, which records that the keys are gone.

The request is durable. A background worker reads the request facts from the log and tries again after a crash, on any server process. The order in step 3 makes a repeat safe: while a DEK record exists, the worker can find the KEK that still wraps it.

One limit applies when more than one server process runs. Each process keeps the DEKs that it unwrapped in memory, for 5 minutes at most, so that it does not read the key store for each request. After a process applies the request, its normal key lookup returns no key, even from memory. A process that has not yet applied the request can still use a key from its memory until the 5 minutes end (ADR-007).

The request also starts an account cleanup job immediately. If the process stops before it records the account deletion, the job records it. The job retries unfinished steps, such as removal of channel memberships and avatar files (FDR-018).

Other users see the result live. Their apps get a `UserAccountDeletedEvent` and discard the profile and the loaded message text of that user (FDR-018). The messages become placeholders.

## Time to review reports

One setting, `core.deletion_grace_days`, delays key destruction and the removal of old message versions and their files (FDR-066 and FDR-069). The default is zero days. The operator can select up to 30 days.

An open report refers to the exact message version that the member shared (FDR-068). A reviewer can read that version until the first applicable deadline. This read bypasses the normal key cache. A report never keeps a separate copy or extends the deadline. After expiry, the reviewer can still see the author, the time of the message, the report and its note. If the private report itself is unreadable, the inbox shows a warning for that case. The reviewer can still dismiss it. Closing the case ends access to the reports immediately. The same delay starts at closure for the separate case key. A durable job destroys that key when the delay ends.

## What the user key does not cover

Attachments are not encrypted with the key of the user. The same is true for files derived from them, such as thumbnails. Key destruction does not affect them. Account deletion records an `AssetDeletedEvent` for each such file and removes the stored bytes explicitly (ADR-007).

The deletion of one message destroys no key. Chatto stores message text in a private body fact, separate from the public fact that a message was posted. A delete appends a public retraction, and a durable job then erases the body from the log (FDR-004).

The reason for a room suspension is not encrypted. Account deletion removes the suspensions of that user from the Moderation page, server memory, and new projection snapshots. The log keeps the original fact with its reason, as part of the moderation history (FDR-018).

Projection snapshots are a cache of derived state on disk. Chatto encrypts them with a key derived from the server secret, not with user keys. For this reason, a snapshot must not contain decrypted personal data or plain message text (ADR-050). Sensitive fields stay encrypted with the user keys inside the snapshot, so crypto-shredding also applies there.

## Read the code

- [pkg/datacrypto/datacrypto.go](repo:pkg/datacrypto/datacrypto.go): key generation, encryption, and key wrapping.
- [cli/internal/encryption](repo:cli/internal/encryption): the Chatto facade and the data that it binds into each ciphertext.
- [cli/internal/kms/builtin.go](repo:cli/internal/kms/builtin.go): the default KMS, which keeps KEKs in `ENCRYPTION_KEYS`.
- [cli/internal/dekstore](repo:cli/internal/dekstore): the wrapped DEK records in `RUNTIME_STATE`.
- [cli/internal/core/user_key_shredding.go](repo:cli/internal/core/user_key_shredding.go): the request, the worker, and the order of destruction.
- [cli/internal/natsresources/natsresources.go](repo:cli/internal/natsresources/natsresources.go): the backup rule of each NATS resource.
