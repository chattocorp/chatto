# FDR-070: Personal API Keys

**Status:** Active
**Last reviewed:** 2026-12-23

## Overview

A person can run an integration as their own account without sharing a
password or keeping an interactive session open.

## Behavior

- In account settings, open **API Keys** to create, list or revoke named
  keys. Each account can have up to 20 active keys. Show creation time, last use or never used, expiry and selected
  protected roles. Show the secret once. Replace a lost key.
- Use the key as a bearer credential for ConnectRPC and realtime. Actions
  appear under the person's identity. Permission changes apply to the key.
- Ordinary keys can have an expiry. To include protected roles, select
  assigned roles, set an expiry and confirm the selection interactively.
  Explain that owner selection gives owner authority. The selection applies
  until expiry or revocation while the roles remain assigned, independently
  of the 15-minute privileged mode session. A newly assigned unrelated role
  cannot join that selection. Removing and reassigning a selected role
  does not restore that selection. Create a new key to use it again.
- Revocation blocks new use immediately and closes affected live connections.
  Expiry and account deletion end access. Password changes, resets,
  deactivation and signing out of all sessions invalidate existing keys
  permanently. Warn about key revocation before signing out everywhere.
  Reactivation requires new keys. Revoking one key leaves other valid keys
  alone. Adding the first password or disconnecting an external identity
  preserves existing keys.

## Design Decisions

### 1. Use current account authority

**Decision:** Apply ordinary permissions and only the confirmed protected roles.
**Why:** Automation must track changes to the account without borrowing an interactive elevation.
**Tradeoff:** An ordinary permission grant can expand a key's access. Optional narrower permission limits are a later feature.

### 2. Require an interactive session for key creation

**Decision:** Require fresh first-party authentication. A personal key cannot activate privileged mode, satisfy a fresh sign-in check, issue sessions, create personal or bot keys, or issue webhook credentials.
**Why:** A copied key must not create another long-lived credential through these flows.
**Tradeoff:** The person must return to settings to rotate a key.

## Gates

Clients discover `ApiKeyService` through the `apiKeys` feature. Use the
`personal` owner with the expected account ID for all three operations. Only a signed-in human
can list or revoke their keys. Create keys directly on the issuing server.
A key cannot change passwords, verify email, link sign-in methods, register push subscriptions or delete
the current account. Calls do not retain protected role selections. System-only operations remain unavailable even with owner selected.

## Related

- **ADRs:** [ADR-135](../adr/ADR-135-public-api-principals.md), ADR-046, ADR-096, ADR-105, ADR-127
- **FDRs:** FDR-018, FDR-023, FDR-038, FDR-046, FDR-071
