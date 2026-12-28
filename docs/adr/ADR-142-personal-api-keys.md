# ADR-142: Personal API key authentication

**Status:** Accepted
**Date:** 2026-12-28

## Context

A person needs unattended access without sharing a password or keeping a
browser session active. Bot credentials use a different permission model.
A copied key must not be sufficient to create another credential.

## Decision

Derive the account principal from one verified credential. Reject invalid
credentials and mismatched account details. Carry the key ID separately
from the user ID. Explicit authorization headers preclude cookie fallback.

Extend ADR-046 with a distinct credential kind. Generate an opaque random
secret and show it once. Persist issuance and revocation as user aggregate
EVT facts with stable key ID, verifier, encrypted name under the user's key,
expiry and protected role assignment event IDs. Use the event envelope for creation time. Never
persist the raw secret. Hide revoked records from active lists. Delete access
with the account and apply normal user key shredding to names.

Require fresh first-party session authentication for issuance. At each
request, prove the user projection current against the stream leader as for
bot keys. Check active account, generation, key, expiry and revocation.
Fail closed if freshness cannot be established. Do not apply ADR-127's
runtime session grace window. Revalidate at realtime setup, on key and
account invalidation, periodically and at expiry. Subscribe before checking
to close setup races. Terminate on failure. Recheck authority before further
delivery and commands. Do not promise recall of data already in flight.

Extend ADR-096 and ADR-105 only for personal keys. Intersect the confirmed
protected roles with current assignments on each use. Compare assignment event IDs. Removing a role or assignment
permanently invalidates that selection. Apply ordinary denies.
Only explicit selection of an assigned owner role enables its override.
Never borrow session activation or create an artificial session deadline.
Keys cannot satisfy fresh authentication or mint sessions, API keys or
webhook credentials. Preserve bot behavior.

During issuance, compare the session generation with the current generation
inside each retry on the user aggregate. During replay, each generation
change removes all earlier keys and closes their watchers. Event order
decides validity. Never persist stream sequence numbers in issuance facts.

Check the exact ConnectRPC procedure before dispatch. Deny new methods
until their personal key policy is explicit. Keep target checks, such as
the self-deletion guard, in the handler. Direct asset reads use account
authorization. MCP still requires its own grant for a human account.

## Consequences

- Validating every request requires access to the stream leader.
- Operators can revoke a compromised account's keys by resetting its password.
- A key can exercise delegated authority, including assigning roles. Keep
  privileged selections narrow and set short deadlines.
- Clients must use the shared service described in [FDR-070](../fdr/FDR-070-personal-api-keys.md).
