# ADR-139: Use Typed Principals on the Public API

**Status:** Accepted
**Date:** 2026-12-28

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
Plan removal for 0.8.0 after the replacement workflows ship.

### Authenticate once and carry the principal

Represent an authenticated caller as a human, bot or system. Carry the
credential kind separately from the actor. A human uses a session. A bot keeps its existing authority ceiling.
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
asset HTTP routes and browser flows.

Keep input checks, rate and size limits, uniqueness, target suspensions,
room lifecycle, last sign-in method, encryption, retry identity and optimistic
concurrency (ADR-087). Record SystemActorID for system actions. The EVT envelope
stores the configured key name at the time of each write. Treat this value
as audit metadata only. Record the procedure, key name and result code for
RPCs. Never record the credential, verifier or client address.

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

- Test spoofed headers, proxy misconfiguration, IPv4 and IPv6 boundaries,
  wrong-key networks, secret rotation, invalid bearer with valid cookie,
  anonymous and unknown principals, and denial on unsupported transports.
- Test system access to a restricted target and denial to ordinary callers
  against the same fixture. Verify audit attribution and domain rejection.
  A leaked key from an allowed network can expose the whole server.
- Socket permissions and system credentials stay independent. A system
  key requires a working HTTP listener. The socket remains available for
  initial provisioning and history imports.
