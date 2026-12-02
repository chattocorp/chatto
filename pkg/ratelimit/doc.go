// Package ratelimit limits the rate of events per key with named buckets.
//
// An application declares its buckets once with New. Each bucket has a
// Policy and a Backend. A Local bucket keeps its state in process memory and
// limits each replica on its own. A Shared bucket keeps its state in a NATS
// key-value bucket, so its policy holds for all replicas. Both use the
// generic cell rate algorithm (GCRA), which keeps one timestamp per key.
//
// A Shared bucket keeps the NATS load small: it denies from its cached state
// without a request, it writes once for an allowed unit in the normal case,
// and a per-replica limit bounds its requests over all keys.
//
// Keys are opaque to the package. They must not contain personal data. The
// package never logs keys.
package ratelimit
