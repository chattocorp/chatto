# ADR-139: Use Typed Principals on the Public API

**Status:** Accepted
**Date:** 2026-12-23

## Context

The local Operator API trusts Unix socket permissions. Its handlers can
provision the first account, recover access and import history without a
user. The public ConnectRPC handlers usually require a user. Keeping both
contracts duplicates commands and forces remote automation onto the host.
A network credential trades the protection of a local socket for a secret,
transport security and a reliable client address.

## Decision

Use the public ConnectRPC listener and the existing resource and administrative
tiers of ADR-042, ADR-044 and ADR-045. Keep the optional Unix socket,
`chatto.operator.v1` and the existing `chatto operator …` commands through 0.7.x.
Remove them in 0.8.0 after [migration](../development/operator-api-parity.md).
This gives local scripts and container users a release to migrate without
requiring an immediate change to their recovery procedure.

### Authenticate once and carry the principal

Represent an authenticated caller as a human, bot or system. Carry the
credential kind and opaque credential ID separately from the actor. A human
uses a session or personal key. A bot keeps its existing authority ceiling.
System has no user ID. Never derive authority from a missing credential,
a client field, an actor string or an internal context. An explicit but
invalid Authorization header precludes cookie fallback. Reject ambiguous
credentials and unknown kinds. Keep internal work distinct from public calls.

Classify each RPC before admitting system credentials. Default to rejection
until the method has an explicit principal contract and tests. Use one
decision in core to bypass **all** authorization for an authenticated system
principal on target-based operations, including RBAC, protected roles,
membership, hierarchy, viewer permission filters and step-up requirements
for administration. This includes access to private content, including direct
messages, on target-based reads. Treat the key as full server authority.
Never synthesize a user or infer impersonation. Require a real account for
personal state, session issuance, presence, calls and other viewer-only
operations. Separate target data from viewer state where needed. Keep
system credentials out of realtime, MCP (ADR-085), cookies, OAuth, direct
asset HTTP routes and browser flows. Use ConnectRPC for uploads.

Keep input checks, rate and size limits, uniqueness, target suspensions,
room lifecycle, last sign-in method, encryption, retry identity and optimistic
concurrency (ADR-087). Preserve system-only inputs and operations in the
inventory. Write SystemActorID as actor and retain mapped authors and source
actors separately. Include a safe, unique configuration identifier in audit
metadata. Never log secrets, key labels supplied by users, raw addresses,
login identifiers or provider subjects.

### Personal credentials

Extend ADR-046 with a distinct credential kind. Generate an opaque random
secret and show it once. Persist issuance and revocation as user aggregate
EVT facts with stable key ID, verifier, encrypted name under the user's key,
creation, expiry, auth generation and selected protected role IDs. Never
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
protected roles with current assignments on each use. Use stable role
identities or invalidate selections on role deletion. Apply ordinary denies.
Only explicit selection of an assigned owner role enables its override.
Never borrow session activation or create an artificial session deadline.
Keys cannot satisfy fresh authentication or mint sessions, API keys or
webhook credentials. Preserve bot behavior.

### System credentials

Generate 32 random bytes with a distinct token prefix. Store only a verifier
in configuration. Compare fixed-size verifiers in constant time. Require
unique non-secret identifiers and verifiers and at least one valid CIDR per
key. Reject invalid configuration at startup, including unrestricted /0
and IPv4-mapped prefixes shorter than /96. Normalize mapped IPv4 addresses.
Do not expose keys or verifiers through configuration reads or diagnostics.

On every request require both the secret and a matching client address.
Reject Origin-bearing requests. Require TLS except for direct loopback.
Accept TLS termination only at an explicitly trusted proxy over a protected
hop. Reject forwarding headers from untrusted peers. For trusted proxies
require a valid sanitized address chain, walk from the peer past trusted
hops and use the first untrusted address. Reject missing or ambiguous
evidence. Never use a trusted proxy as the client. A silent unconfigured
proxy is indistinguishable from a direct client. Keep its address outside
allowed ranges. Return the same unauthenticated result for bad secrets and
disallowed addresses.

## Consequences

- Strict checks cost leader reads. Test revocation from another replica,
  expiry on an idle socket, generation changes, protected role loss and
  inability to derive credentials. Replay must preserve revocations.
- Test spoofed headers, proxy misconfiguration, IPv4 and IPv6 boundaries,
  wrong-key networks, secret rotation, invalid bearer with valid cookie,
  anonymous and unknown principals, and denial on unsupported transports.
- Test system access to a restricted target and denial to ordinary callers
  against the same fixture. Verify audit attribution and domain rejection.
  A leaked key from an allowed network can expose the whole server.
- Deprecate the Operator API in 0.7.0. Keep socket permissions and key
  authentication separate. Neither transport falls back to the other.
  Publish the [migration steps](../../apps/docs-website/src/content/docs/guides/operations/operator-cli.mdx#migrate-scripts)
  before release. Preserve stored history, import receipts and existing bot keys.
