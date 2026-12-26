# ADR-141: Select Key Providers for Core and Search

**Date:** 2026-12-26

## Status

Accepted.

## Context

[ADR-007](ADR-007-per-user-encryption-with-crypto-shredding.md) separates
key encryption keys (KEKs) from wrapped data encryption keys (DEKs).
Core reads encrypted data during normal operation and replay. Standalone
Bleve search must also read old messages to rebuild its index. If these
runtimes select providers independently, one can lose access to history
that the other can still read.

## Decision

Core and Bleve search use [`kms.NewProviders`](../../cli/internal/kms/builtin.go).
Each runtime supplies its own handle to `ENCRYPTION_KEYS`. The constructor
currently selects the built-in KMS for all three interfaces. Search takes
only the wrapper and legacy reader. This separation limits dependencies
in code. The underlying bucket permissions still determine storage access.

- `KeyWrapper` creates, checks and shreds KEKs. It wraps and unwraps keys
  with authenticated context. User DEKs and the AT Protocol signing key
  for each HTTPS origin stay wrapped in `RUNTIME_STATE`. Core unwraps the
  signing key to sign requests. Private reports use a separate case KEK
  for submission keys. That KEK cannot decrypt the reported message.
- `LegacyKeyProvider` returns the raw `user.*` key to read pre-envelope
  bodies. Both runtimes need this path for old messages. The built-in
  wrapper also reads older raw `kek.*` records.
- `CallKeyStore` gives core the short-lived media key for a call.
  These `call.e2ee.*` records have a separate lifecycle. A change to
  the wrapper alone does not protect them.

Keep two deployment choices separate.

1. **Root key protection** ([#4354](https://github.com/chattocorp/chatto/issues/4354)).
   An operator's key protects stored KEKs. The built-in KMS still
   handles plaintext KEKs in the Chatto process and owns individual
   key deletion. Changing the root key need not change user key
   references or message history.
2. **External custody** ([#707](https://github.com/chattocorp/chatto/issues/707)).
   A separate service owns KEKs and performs wrapping and shredding.
   To isolate those KEKs, deny Chatto direct access to their storage.
   Chatto still receives plaintext unwrapped keys. Raw legacy reads
   and call keys need explicit handling before an operator can claim
   isolation for those keys.

## Consequences

The default configuration, persisted records and backup rules stay
unchanged. [ADR-142](ADR-142-file-root-protection.md) adds opt-in file
protection. External custody remains future work. Keep provider selection
in Chatto as specified by [ADR-060](ADR-060-application-neutral-data-cryptography.md).

Every wrapper must reject a different authenticated context, distinguish
a missing key from a storage failure, and allow repeated deletion.
An outage must not cause replay to treat data as erased. A scheduled
deletion alone cannot confirm physical destruction. Preserve the logical
revocation and erasure deadlines in ADR-007. Its five-minute DEK cache
also means a provider cannot observe every read or immediately revoke
a cached DEK by denying new unwraps.
