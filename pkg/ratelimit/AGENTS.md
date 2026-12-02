# Instructions for Agents Working in `pkg/ratelimit/`

Read the root [`AGENTS.md`](../../AGENTS.md),
[`cli/AGENTS.md`](../../cli/AGENTS.md), and
[`authling/AGENTS.md`](../../authling/AGENTS.md) before changing this shared
module. Also follow
[ADR-056](../../docs/adr/ADR-056-extractable-nats-event-sourcing-framework.md)
and [ADR-131](../../docs/adr/ADR-131-shared-rate-limiter.md).

## Boundary

- Keep production code independent of applications.
- This module owns rate limiting with named buckets: the GCRA policy, the
  local backend, and the shared backend on a NATS key-value bucket. Key-value
  client mechanics belong in `pkg/jetstreamutil`.
- Applications own bucket names, policies, replica limits, the key-value
  bucket and its key prefix, key derivation, and the response to a denial.
- Keys are opaque. Never log a key, and never add an API that derives a key
  from personal data. Applications pass HMACs or opaque IDs.
- Never let a raw source address reach a key. A `Shared` bucket can use an
  HMAC of an address with a server secret only in a key-value bucket that
  keeps its data in memory, that backups skip, and whose records expire
  (ADR-131). Keep this rule in the README and in examples.
- The shared backend must not become the load that it limits. Keep the rules
  of ADR-131: a denial from cached state sends no request, an allowed unit of
  a known key sends one write, and every request uses a unit of the replica
  limit. `TestSharedDenialNeedsNoRequest` and
  `TestSharedReplicaLimitBoundsRequests` pin these rules.
- The shared record is an 8-byte big-endian TAT in Unix nanoseconds under
  `{prefix}.{bucket}.{key}`. Applications store these records, so the format
  and the key shape are persisted contracts. Do not change them in place.
- Base exported API changes on actual Chatto or Authling use.
- Production imports are limited to the Go standard library,
  `github.com/nats-io/nats.go`, and `pkg/jetstreamutil`. Tests may also use
  `github.com/nats-io/nats-server/v2`.
- Do not import Chatto or Authling packages.
- `New` panics on a malformed bucket declaration, because declarations are
  program constants. `Allow` returns errors for invalid keys and
  storage failures.
- This module has an independent pre-1.0 version. It has no API stability
  promise.
- The complete module is licensed under Apache-2.0. Keep its source, tests,
  documentation, and standalone license metadata inside that permissive
  boundary.

## Verification

Run:

```sh
mise lint-ratelimit
mise test-ratelimit
mise license-check
```

When Chatto or Authling use the module, also run `mise test-cli` and
`(cd authling && mise test)`.
