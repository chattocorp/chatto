# Instructions for Agents Working in `pkg/datacrypto/`

Follow [the shared rules](../AGENTS.md) and
[ADR-060](../../docs/adr/ADR-060-application-neutral-data-cryptography.md).

## Boundary

- This module owns only random 256-bit key generation, XChaCha20-Poly1305
  authenticated encryption, and authenticated wrapping of 256-bit keys.
- Applications own associated-data construction and domain separation, key
  identities and hierarchies, envelope serialization, storage, KMS
  integration, caching, rotation, and erasure policy.
- Do not import Chatto or Authling packages or encode either product's
  identifiers, formats, or policies.
