# ADR-142: Protect New Built-in Keys with a File Root Key

**Date:** 2026-12-26

## Status

Accepted.

## Context

[ADR-141](ADR-141-key-management-providers.md) separates protection at rest
from external custody. Operators need a way to keep a secret outside NATS
without changing user references, wrapped DEKs in `RUNTIME_STATE` or the
immutable event log. A remote request per KEK read would also put provider
latency and failures on the replay path.

## Decision

Core and Bleve use the same provider selection. Without `core.root_key_file`
and without an activation record, keep the current format. With the file,
wrap one random 32-byte storage key. Use that key locally to wrap each new
KEK and call key with [ADR-060](ADR-060-application-neutral-data-cryptography.md)
primitives. The process handles plaintext keys. This keeps individual deletion
independent of root access and lets a future root rotation update one record.
Replacing a compromised storage key would require a full migration.

The [root provider](../../cli/internal/kms/root.go) identifies its scheme
and current version, wraps with authenticated context and unwraps by stored
version. The file scheme uses one slot (`1`). The path is never its identity.
The file contains exactly 32 random binary bytes. Load it at initialization,
then clear the buffer. Keep the unwrapped storage key for the runtime's life.
Removing the file affects the next start. It cannot revoke a running process.
The five-minute DEK cache from [ADR-007](ADR-007-per-user-encryption-with-crypto-shredding.md)
still applies. Root access logs cannot identify individual reads or unwraps.

### Stored contract

Follow [ADR-084](ADR-084-separate-internal-protobufs-by-storage-contract.md)
in the [key material schema](../../proto/chatto/core/key_material/v1/encryption_keys.proto).
Both envelopes use XChaCha20-Poly1305, a fresh 24-byte nonce and 48 bytes of
ciphertext including the tag. Associated data starts with the literal domain
below and the 16-byte random storage key ID. Each subsequent string has an
unsigned 64-bit big-endian byte length followed by its bytes.

- `root.storage` stores a version 1 StorageKey. Authenticate `chatto:storage:v1`,
  the ID, `root.storage`, `file-xchacha20-poly1305-v1` and the root key version.
  Store the nonce followed by ciphertext in the provider payload.
- UserKeyEncryptionKey retains its algorithm and exactly one of the original
  key or field 3, a version 1 ProtectedKey. Authenticate `chatto:record:v1`,
  the ID, full KV reference and inner algorithm. Reject unknown versions,
  wrong sizes, mismatched IDs and mixed representations. Old readers see
  an empty key and reject it. Exactly 32 bytes at a KEK or legacy user
  reference always means a raw key. Call keys have no raw form.

This covers new user KEKs (including those used for AT Protocol signing
keys), private report case KEKs and LiveKit media keys. Existing raw KEKs,
legacy direct user keys and plaintext Protobuf records remain readable and
unchanged. New data under an existing KEK still depends on that unprotected
key. Binding prevents swaps between references. Mixed formats cannot stop
a bucket writer from substituting plaintext or restoring old state. This
does not protect a compromised process, search indexes, configuration,
runtime credentials, snapshot secrets or external assets.

### Activation and recovery

Read the singleton from the leader. On first activation require a complete
scan with no invalid or protected records. Verify a wrap and unwrap before
atomic creation. Concurrent starters read and authenticate the winner.
Refuse startup on storage errors, missing configuration for an active store,
denied access, timeout, wrong root or corrupt envelope. Never fall back to
plaintext on provider failure. Only confirmed key absence means erasure
during replay. Protection failures are distinct from content decryption
errors. Omit paths, references and provider details from diagnostics.

This opt-in transition is an exception to the reader-first rule of
[ADR-114](ADR-114-jetstream-storage-conventions.md). Back up first, stop all
writers and search processes, upgrade and configure them together, then
restart. No rolling activation. Old binaries cannot read protected records
and can still write plaintext. Rollback requires the pre-activation backup
and discards later changes. Removing the setting cannot reverse activation.

Use an encrypted backup with `--include-keys` plus separate custody of the
matching file. Loss of either the singleton or the file can make all protected
keys unrecoverable. Standalone key transfers are blocked because they would
omit the singleton or introduce plaintext. See [FDR-040](../fdr/FDR-040-backup-and-restore.md).

## Consequences

There is one extra leader read on ordinary startup. The first activation
also scans the bucket. No provider request is needed per message.
Local smoke measurements with embedded NATS, default then file protection,
were 15.3 and 14.7 ms for cold core startup with ten users, 81 and 135 µs
for the directory read, and 66 and 73 ms from cold Bleve startup to the
first hit for one message. These are single samples including polling for
search. Use TestColdRootDirectory and TestUnitReplaysEVTAndServesNATSContract
to repeat them. They do not predict production throughput.
