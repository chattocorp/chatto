# Rate Limiter

`github.com/chattocorp/chatto/pkg/ratelimit` limits the rate of events per
key with named buckets. Chatto uses it; Authling does not use it yet.
See
[ADR-131](../../docs/adr/ADR-131-shared-rate-limiter.md) for the design.

## Declare buckets

Declare all buckets once, at startup:

```go
limiter := ratelimit.New(ratelimit.Options{
	Store:     kv, // *jetstreamutil.KeyValue
	KeyPrefix: "rate_limit",
},
	ratelimit.BucketSpec{
		Name:    "auth.login.network",
		Policy:  ratelimit.Every(time.Second, 20),
		Backend: ratelimit.Local,
	},
	ratelimit.BucketSpec{
		Name:         "auth.login_attempt",
		Policy:       ratelimit.Every(time.Minute, 10),
		Backend:      ratelimit.Shared,
		ReplicaLimit: ratelimit.Every(10*time.Millisecond, 200),
	},
)
```

A `Policy` frees one unit every `Interval` and permits `Burst` units at once.
The module uses the generic cell rate algorithm (GCRA), which keeps one
timestamp per key.

- **`Local`** keeps the state in process memory. Each replica enforces the
  policy on its own. Use it for limits that protect capacity.
- **`Shared`** keeps the state in the key-value bucket of `Options.Store`, so
  the policy holds for all replicas. Use it for limits that protect accounts.
  The bucket must allow per-message TTLs (set `LimitMarkerTTL`). Each record
  expires when its key has its complete burst again.

`Interval` multiplied by `Burst` must not be longer than `MaxWindow` (ten
years). `New` panics on a malformed declaration. `Limiter.Bucket` panics on an
undeclared name.

## Check a key

```go
decision, err := limiter.Bucket("auth.login.network").Allow(ctx, networkKey)
if err != nil {
	return err
}
if !decision.Allowed {
	w.Header().Set("Retry-After", strconv.Itoa(decision.RetryAfterSeconds()))
	w.WriteHeader(http.StatusTooManyRequests)
	return nil
}
```

`Allow` uses one unit. To protect an expensive check, such as a password
check, call `Allow` before the check. Do not count only failures with a read
before the check and a unit after it: concurrent requests can all pass the read
and then do more checks than the limit permits.

A key must not contain personal data. Pass an HMAC of an identifier or of a
network, or an opaque ID. Never pass a raw source address. A `Shared` bucket
stores its keys in NATS, so key it by an address only through an HMAC with a
server secret, and only on a key-value bucket that keeps its data in memory,
that backups skip, and whose records expire (ADR-131). A key is 1 to 128 ASCII letters, digits, `-`,
`_`, or `=`, so base64url and hex digests fit.

## NATS load

A `Shared` bucket keeps the last state of each recent key in memory:

- A key that the cached state denies gets a denial without a request.
- An allowed unit of a known key costs one write. A write that conflicts with
  another replica reads the record again.
- Every request uses a unit of `ReplicaLimit`. When it has no free unit, the
  bucket denies without a request. This bounds the NATS requests of a bucket
  to the replica limit multiplied by the number of replicas.

A storage error is returned to the caller. The module does not decide for the
caller when NATS is unavailable.
