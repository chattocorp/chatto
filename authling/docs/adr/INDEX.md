# Authling Architecture Decision Records

This directory contains architecture decisions specific to Authling. Number
Authling ADRs independently, beginning with ADR-001.

Repository-wide decisions currently live in:

- [Root ADR-056: Incubate an Extractable NATS Event-Sourcing Framework](../../../docs/adr/ADR-056-extractable-nats-event-sourcing-framework.md)
- [Root ADR-057: Temporarily Incubate Authling in the Chatto Repository](../../../docs/adr/ADR-057-temporarily-incubate-authling.md)
- [Root ADR-058: Extract an Application-Neutral Embedded NATS Runtime](../../../docs/adr/ADR-058-application-neutral-embedded-nats-runtime.md)
- [Root ADR-059: License Shared Framework Modules under Apache-2.0](../../../docs/adr/ADR-059-apache-license-shared-framework-modules.md)
- [Root ADR-060: Extract Application-Neutral Data Cryptography](../../../docs/adr/ADR-060-application-neutral-data-cryptography.md)
- [Root ADR-061: Extract Application-Neutral Configuration Loading](../../../docs/adr/ADR-061-application-neutral-configuration-loading.md)

## Decisions

| # | Decision | Status | Date |
|---|----------|--------|------|
| [ADR-001](ADR-001-event-sourced-nats-architecture.md) | Build Authling on an Event-Sourced NATS Architecture | Accepted | 2026-07-31 |
| [ADR-002](ADR-002-hierarchical-keys-and-cryptographic-erasure.md) | Protect User Data with Hierarchical Keys and Cryptographic Erasure | Accepted | 2026-07-31 |
| [ADR-003](ADR-003-server-rendered-templ-ui.md) | Render the User Interface with templ and Embedded Vite Assets | Accepted | 2026-07-31 |
| [ADR-004](ADR-004-cimd-native-openid-provider.md) | Provide OpenID Connect with CIMD-Native Client Discovery | Accepted | 2026-08-01 |
| [ADR-005](ADR-005-tinybase-account-data-sync.md) | Synchronize Account Data with a Durable TinyBase Peer | Superseded | 2026-08-02 |
| [ADR-006](ADR-006-oidc-authorized-account-data.md) | Authorize Global Account Data Through OpenID Connect | Superseded | 2026-08-02 |
| [ADR-007](ADR-007-limit-authling-to-identity-provider.md) | Limit Authling to Identity-Provider State | Accepted | 2026-08-14 |
| [ADR-008](ADR-008-automatic-oidc-signing-key-rotation.md) | Automatically Rotate OIDC Signing Keys | Accepted | 2026-08-21 |
| [ADR-009](ADR-009-live-presentation-settings.md) | Record Presentation Settings in the Primary Event Log | Accepted | 2026-10-30 |
| [ADR-010](ADR-010-resource-access-and-refresh-tokens.md) | Issue Resource-Bound JWT Access Tokens and Rotating Refresh Tokens | Accepted | 2026-11-13 |
| [ADR-011](ADR-011-profile-pictures-in-nats-object-store.md) | Store Profile Pictures in a NATS Object Store | Accepted | 2026-12-02 |
