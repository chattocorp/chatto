# ADR-131: One Rate Limiter With Named Buckets

**Date:** 2026-12-02
**Status:** Accepted

## Context

Chatto and Authling limit request rates in many places. Each place has its own
code:

- MCP admission (`cli/internal/mcpserver/admission.go`) keeps keyed
  `x/time/rate` limiters in process memory. It limits per client network, per
  credential, per account, and in total. It bounds the number of keys that it
  keeps.
- Realtime catch-up (`cli/internal/http_server/realtime_catchup.go`) keeps its
  own token buckets per user in process memory.
- Password reset keeps a `password_reset_request.{hmac}` reservation in
  `RUNTIME_STATE`: one link per account every five minutes (FDR-023).
- The push test notification keeps a
  `push_test_notification_throttle.{userId}` key in `RUNTIME_STATE`.
- Authling counts failed logins with `storage.IncrementCounter`, a
  fixed-window counter in its key-value bucket that uses OCC and a per-key TTL.

Chatto does not limit failed password logins (`/auth/login`,
`/auth/browser/login`, `/oauth/token`), and it does not limit the auth routes
per source address ([#221](https://github.com/chattocorp/chatto/issues/221)).
The activity limits of [#2932](https://github.com/chattocorp/chatto/issues/2932)
also need a limiter.

No Go rate-limiting library uses NATS as its store. The distributed libraries
use Redis, memcached, etcd, or DynamoDB. `github.com/throttled/throttled/v2`
has a GCRA limiter with a store interface that a NATS key-value bucket can
implement: create a key with a TTL, and compare-and-swap with a TTL.
`pkg/jetstreamutil` already supplies `UpdateWithTTL` for the second operation.

Chatto runs in more than one replica. A limit that must hold for all
replicas needs shared state. But if every request writes to NATS, then an
attacker can cause one replicated write for each request. That is the load
that a limiter must prevent.

## Decision

### A shared module

Add the independently versioned shared framework module
`github.com/chattocorp/chatto/pkg/ratelimit` under `pkg/ratelimit/`, licensed
under Apache-2.0. It follows the module rules of ADR-056: it is
application-neutral, it imports only the Go standard library, `nats.go`, and
`pkg/jetstreamutil`, and it does not import Chatto or Authling packages.
Chatto and Authling will both use it.

We write the algorithm ourselves and do not use `throttled`. GCRA is short,
the store adapter for `throttled` would be most of the work, and we need two
backends with one API and bounded process memory.

### Named buckets

An application declares its buckets once, at startup. A bucket has:

- a name, for example `auth.network` or `auth.login_attempt`. The name
  is a key-value key token.
- a policy: a rate (one event every interval) and a burst.
- a backend: `Local` or `Shared`.

A caller gets a bucket by its name. An unknown name is a programming error.
A bucket has one operation: `Allow(ctx, key)` uses one unit and returns a
decision: allowed or not, and the time after which a retry can succeed.

A caller that protects an expensive check calls `Allow` before the check, also
when the check then succeeds. The module has no read-only check. A read before
the check and a unit after a failure would count only failures, but
concurrent requests can all pass the read, so more checks than the limit
permits would run.

The key is opaque to the module. The application supplies a key that contains
no personal data: an HMAC of a login name, an HMAC of a network, or an opaque
ID. Chatto derives these keys with the HMAC helpers in
`core/runtime_token_keys.go`. The module never logs keys.

**No raw source address reaches NATS.** A key that comes from a source address
is always an HMAC with a server secret. Without the secret, the key does not
give back the address. A `Shared` bucket can use such a key only in a
key-value bucket that keeps its data in memory, that backups skip, and whose
records expire, such as Chatto's `MEMORY_CACHE`. Chatto gets the address from
the HTTP server through its trusted-proxy configuration. It uses the complete
IPv4 address or the `/64` prefix of an IPv6 address, and it uses an HMAC of
that network in the key. Log messages about a denial name the bucket, not the
key. Chatto's auth audit facts already keep HMAC-hashed addresses in `EVT`,
which backups include, so these keys add less exposure than those facts.

**Pair a strict limit per source with a looser limit per target.** When an
attacker can use a limit against a different user, for example by throttling
the login name of that user, one shared limit per target is not sufficient.
Use two `Shared` buckets for one action: a strict bucket keyed by the target
and the source network, and a looser bucket keyed by the target only, with a
policy above the strict one. One network can then throttle the target only for
itself, on every replica and after restarts, and the looser bucket still
bounds the attempts from many networks. A `Local` bucket does not work for the
strict limit: each replica counts it on its own, and a restart clears it.
Chatto's password login uses this pair and pins the relation of the two
policies in a test (FDR-023).

Chatto applies both password-attempt limits by default. Operators behind a
reverse proxy set `webserver.trusted_proxies` so Chatto can distinguish client
networks. Without this setting, `auth.login_attempt_network` gives all users
behind the proxy one shared allowance for each login name or email address.
If an operator enables the separate `auth.network` limit, it also gives
requests on the covered routes through that proxy one shared allowance.

### The algorithm

Both backends use GCRA. The state of a key is one theoretical arrival time
(TAT). For the shared backend, the value is a big-endian Unix time in
nanoseconds. The record expires when the TAT is in the past, so a key that
stops sending requests leaves no state.

The shared backend uses the clock of the replica. A clock difference between
replicas changes a limit only by that difference. NTP keeps this small.

### Two backends

**`Local`** keeps the state in process memory. It bounds the number of keys and
removes expired keys first. Each replica enforces the limit on its own, so N
replicas permit up to N times the limit. Use it for limits that protect
capacity: limits per source address, MCP admission, realtime catch-up, and
the total limit of a replica.

**`Shared`** keeps the state in a key-value bucket that the application
supplies through `jetstreamutil.NewKeyValue`. The limit holds for all
replicas. Use it only for limits that protect accounts or that a rule
requires, for example login attempts per submitted identifier, password reset
requests, and the activity limits of #2932. Chatto uses `MEMORY_CACHE` for
this backend. That
bucket keeps its data in memory, is replicated, has per-key TTLs, and backups
skip it. If all NATS servers restart, the limits start again from zero. The keys
are `rate_limit.{bucket}.{key}`.

### Limits on NATS load

The shared backend must not become the load that it prevents:

1. **Local check first.** Each shared bucket has a total local limit for each
   replica. A request that the local limit denies does not reach NATS. This
   bounds the NATS writes of a bucket to the local total multiplied by the
   number of replicas, also when many sources stay under their own limits.
2. **Denials are cached.** When the shared backend denies a key, the replica
   keeps the retry time in memory. Until that time, it denies the key without
   NATS. Attacks cause mostly denials, so attacks cause mostly local work.
3. **One write in the normal case.** The replica keeps the last revision and
   TAT of each recent key. `Allow` writes with that revision through
   `UpdateWithTTL` and reads from NATS again only on a revision conflict. A key
   that the replica does not know is written with revision 0, which succeeds
   only when the key has no message. An expiry marker gives the revision for
   the next write.
4. **Each request uses the replica limit.** Every read and write of a shared
   bucket uses one unit of its replica limit, so rule 1 bounds reads too.

### Errors and responses

A storage error from the shared backend is returned to the caller. The module
does not allow or deny for the caller. On the paths of #221 and #2932, the
operation also needs NATS, so the caller returns the error.

A denied HTTP request gets `429 Too Many Requests` with `Retry-After`. A denied
ConnectRPC call gets `resource_exhausted` with the retry time. The response is
the same for a key with an account and a key without one. Keys come from what
the client submits, not from the account that it names, so a denial does not
show if an account exists or which identifiers belong to one account.

### Moving existing limiters

| Current limiter                               | Change                                                                                                                                                                                                                       |
| --------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Realtime catch-up rates                       | Two `Local` buckets per user. The concurrency semaphore and the one-catch-up-per-user rule stay.                                                                                                                             |
| `push_test_notification_throttle.{userId}`    | A `Shared` bucket with one unit every ten seconds.                                                                                                                                                                           |
| MCP admission keyed limiters                  | No change. Each entry joins a rate with a count of requests in progress, and eviction keeps entries with requests in progress. Separate buckets would add code.                                                              |
| `password_reset_request.{hmac}`               | No change. It is a reservation for one delivered link: a failed delivery releases it. A bucket cannot give back a unit.                                                                                                      |
| Authling failed-login counter                 | No change. Authling hides a throttled login as a wrong password, checks the password also when throttled, and resets the count after a correct login. These are Authling product rules; a change needs an Authling decision. |
| Email code counters (`email_otp.*.challenge`) | No change. They limit the attempts on one code, not a rate.                                                                                                                                                                  |
| Slow mode (FDR-035)                           | No change. It is a room setting, not abuse protection.                                                                                                                                                                       |

When a moved limiter changes its key family, the old keys expire through
their TTLs. A replica of an older version still uses the old keys during a
rolling upgrade, so a limit can permit up to twice its rate for that time.

FDR-023 and the FDRs of the features that get limits record the buckets and
their policies.

## Consequences

- One API serves all limits. A new limit is a bucket declaration and one call.
- Limits per source address do not use NATS. They are less exact with more
  replicas, which is acceptable for capacity limits.
- Account and activity limits hold for all replicas. A normal check writes
  once to an in-memory bucket. A denial during an attack needs no NATS.
- The module needs its own `AGENTS.md`, license metadata, mise tasks, and CI
  job, as the other shared modules have.
- Limits on a moved feature can be twice as permissive during a rolling
  upgrade.
- A full NATS restart clears the shared limits.
- During a distributed attack, the local total limit of a shared bucket can
  also deny ordinary users on that replica. This protects NATS and the server,
  and the denial ends when the attack stops.
- We maintain the GCRA code and its tests ourselves.
