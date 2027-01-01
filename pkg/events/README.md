# Events

`github.com/chattocorp/chatto/pkg/events` supplies the core reusable mechanics
for the repository-wide
[Loom Architecture](../../docs/adr/ADR-073-define-the-loom-architecture.md). It
is an envelope-neutral event-sourcing framework for NATS JetStream, providing
optimistic-concurrency-controlled publication, ordered projection replay,
startup and read-your-writes barriers, optional snapshot or checkpoint restore,
exact stream-message reads with optional process-local caching, bounded subject
reads, and bounded durable pull-worker execution. Key-value reads through the
stream leader and retried resource provisioning are in
[`pkg/jetstreamutil`](../jetstreamutil/README.md).

The intended reader is an application integrator. This module owns ordering,
OCC, replay, and delivery mechanics; the application owns event codecs,
subjects, authorization, stream identity, consumer configuration, and domain
completion rules. The package must not import an application's envelope or
domain types.

## Read exact stream messages

`StreamMessageReader` loads opaque records by exact stream sequence. It limits
concurrent broker reads across requests, removes duplicate sequences in one
call, and preserves caller order. Set `CacheIdleTTL`, `CacheMaxBytes`, or both
to keep successful reads in a process-local cache. Idle expiry is sliding.
The byte limit uses least-recently-used eviction and estimates each entry from
its payload, metadata strings, and fixed storage overhead. The cache copies
record bytes and never stores a decoded application object. The framework uses
`ttlcache` for synchronized storage, touch-on-hit expiry, and eviction.

Run the reader once with the application lifecycle so expired entries are
reclaimed when they are not accessed again. Use `Forget` after
application-owned physical deletion. Use `Clear` when the complete local cache
must be discarded, including when a stream can be recreated with the same
name. Pass a `Logger` to get debug summaries for direct cache misses, batch
hits and misses, expiry cleanup, and cache clearing. These summaries include
counts, LRU evictions, and read durations. They do not include subjects or
payloads.

```go
reader, err := events.NewStreamMessageReader(stream, events.StreamMessageReaderOptions{
	CacheIdleTTL:  15 * time.Minute,
	CacheMaxBytes: 256 << 20,
	Logger:        logger,
})
if err != nil {
	return err
}
go reader.Run(ctx)

records, err := reader.Messages(ctx, sequences)
```

The cache is a disposable read accelerator. EVT or another application-owned
stream remains the source of truth.

## Publish opaque events

Mutation callbacks choose their consistency boundary explicitly:

- `AtSubject(filter)` reruns a decision when that subject or aggregate filter
  changes;
- `AtStreamTail()` reruns a decision after any intervening stream event, for
  invariants that span the complete stream; and
- `Unguarded()` runs the decision once and commits without a guard, for facts
  that do not depend on state.

`ExecuteMutation` invokes the application decision, atomically commits opaque
records with OCC, and reruns the complete decision after conflicts. Logical
event IDs must remain stable across attempts. Multi-record decisions require
the bound stream to enable JetStream `AllowAtomicPublish`.
For a single-record decision, `MutationResult.Committed` is false when
JetStream acknowledges the stable message ID as a duplicate; callers can
therefore distinguish a newly committed fact from an idempotent retry.

A write whose records or permission depend on state carries an OCC guard. An
`Expectation` names the tail that must still have its expected last sequence:

- `ExpectSubjectSeq(seq)` guards the record's own subject;
- `ExpectFilterSeq(filter, seq)` guards an exact subject or a wildcard filter,
  for example an aggregate's all-events filter; and
- `ExpectStreamSeq(seq)` guards the complete stream.

`AndStreamSeq` adds a stream guard to a subject guard. Pass the guard to
`AppendAt`, or set it as `Expect` on an `EncodedBatchEntry`. Only the first
batch entry can carry a stream guard, and at least one entry must carry a
guard. A filter guard on exactly the record's subject sends the shorter
own-subject header.

A fact whose records and permission do not depend on state that a concurrent
write can change does not need a guard. `AppendEventually` publishes one such
record, and `ExecuteMutation` with the `Unguarded` boundary publishes one or
more records atomically. A guard could not change their outcome, but NATS
stores the guard headers with every message, and a guard on a shared subject
serializes unrelated writers. Stable record IDs keep retries idempotent
within the stream's de-duplication window.

`EncodedRecord.TTL` optionally requests broker-side expiry for one record when
the application-owned stream enables JetStream `AllowMsgTTL`. A zero value uses
the stream retention policy. The framework only publishes the TTL header; the
application remains responsible for semantic expiry in projections and APIs.

```go
result, err := log.ExecuteMutation(ctx, events.AtSubject(aggregateFilter),
	func(ctx context.Context, attempt events.MutationAttempt) ([]events.EncodedMutationEntry, error) {
		// Wait for application projections, authorize, and derive the event here.
		return []events.EncodedMutationEntry{{Subject: subject, Record: record}}, nil
	})
```

## Build a projection

The optional [`intern`](intern/README.md) subpackage provides local and
concurrent ID tables and compact string arenas for projection storage.
Applications own their lifetime and sharing. The projector does not require
interning, and handles never enter snapshot or event formats.

The optional [`table`](table/README.md) subpackage stores projection rows by
primary key and keeps their secondary indexes correct. Use it when a projection
finds the same rows by more than one key.

The optional `memsize` subpackage estimates the heap memory of values, slices,
and maps. Use it to report the size of a projection in diagnostics. Its tests
compare the estimates with the real heap.

Projection implementations must be non-nil pointers. The pointer is an
ownership invariant: the projector and the application's read side must share
one mutable state object.

```go
projection := &MyProjection{}
projector, err := events.NewDecodedProjector(js, stream, projection, decodeEvent, events.ProjectorOptions{
	Logger:              logger,
	ConsumerName:        "my_projection",
	ConsumerDescription: "Application read model",
})
if err != nil {
	return err
}

go projector.Run(ctx) // one Run call per Projector instance
if err := projector.WaitForStartup(ctx); err != nil {
	// Do not serve reads after a failed startup replay.
}
```

`Run` is single-use. After cancellation or failure, construct a new projector.
If a client request times out and `Run` returns while its context is still
active, the projector fails. `Err` and pending waits report the failure.

An event can need a service that gives no answer for a short time, for example
a key store. Return `Retryable(err)` from `Prepare`, or from `Apply` before its
first change. The projector then tries the same event again, with pauses of up
to two seconds. It applies no later event before it, so state stays behind but
correct, and `WithReadBarrier` works between attempts. If the event still fails
after one minute, the projector fails. During the pauses, `Status` reports the
operation `retry`. Startup and live batches are not retried. Do not mark an
error that a new attempt cannot correct, such as an invalid event.

`ProjectorOptions` configures the projector at construction. Invalid options
make the constructor return an error. The optional consumer identity gives
each consumer a readable name and description metadata. Use static labels
without personal data or secrets. The framework adds a random suffix to
separate replicas and the SDK adds a generation number for recovery. Labels do
not change snapshot contracts.

Projections can implement `StartupBatchEventProjection` to commit replay events
in groups. `LiveBatchEventProjection` separately enables batches after the
captured startup target. Set a positive event count and maximum buffer delay.
The timer runs only while a batch is pending. Each batch must apply atomically:
on error, leave the projection unchanged. The projector advances sequence
waiters only after success and reports a failed batch from its first sequence.
Shutdown can discard pending events. Replay starts from committed restore state,
or from retained history when the projection has no restore capability. Other
projections continue to receive individual `Apply` calls.

The projector reads its ordered consumer with one goroutine. It handles each
message completely before it reads the next one. The ordered consumer resets
itself between two reads, for example after a reconnect, missed heartbeats, or
a deleted consumer, and continues after the last message that it returned.
Thus the projector applies events in stream order and exactly once, also
across a reset, and `LastSeq`, waiters, startup, snapshot cutoffs, and
checkpoints never pass an event that is not applied. The projector ignores a
message with a sequence that it already handled. When the consumer stops for
a reason other than the end of `Run`, for example a closed connection, the
projector fails.

An idle projector keeps one pull request open for up to two minutes.
JetStream sends matching events as they arrive and sends a heartbeat every
five seconds while idle. The pull lifetime does not change the 30-second
source check interval.

On exit, `Run` stops consumption, waits until the current message is handled,
and attempts to delete its current ephemeral consumer with an independent
two-second request timeout. Deletion failure does
not replace the run error. Five-minute inactivity expiry remains the fallback
after a crash or a failed cleanup request. Durable workers keep their consumers.
Use `WaitFor`, `WaitForCurrent`, or a subject-aware `StreamPosition` when a
caller needs read-your-writes visibility.

`WaitFor` returns without a stream read when `LastSeq` already covers the
position. Otherwise it waits. When the wait has not ended after 100 ms (at
once when the context has less than 200 ms left), `WaitFor` reads the message at the position from the stream leader once, in
parallel with the wait. It returns an error when that message does not exist,
does not match the position's subject filter, or has a subject that the
projection does not consume, because the projector cannot reach such a
position. When the projector reaches the position, fails, or the context ends
first, `WaitFor` returns at once and cancels the read.

`WaitFor` always rejects a subject filter that cannot match a consumed
subject: an exact subject that the projection does not consume, or a wildcard
filter that has no subject in common with the projection's subject filters.
It needs no stream read for this check. It rejects the other wrong positions
only while the projector has not reached them: a sequence whose subject does
not match the filter, a sequence on a subject that the projection does not
consume, and a sequence that does not exist. When `LastSeq` is already past
such a position, `WaitFor` returns nil. The projection then shows every
consumed event through that sequence, so the result is not stale, but the
caller's mistake is not reported.

### Freshness and stalls

`Status` returns at once, also while a commit blocks: it does not take the
apply barrier. It reports the committed sequence (`LastSeq`), the highest known
matching sequence (`ObservedSeq`), the last commit time and duration, and the
current operation and its duration. `Run` refreshes `ObservedSeq` from the
stream every 30 seconds, so pending work is visible also when delivery stops.

By default, each periodic check reads the last message for each filter.
To reduce idle traffic, create one `NewProjectionSourceChecks(resolve)` per
stream in the process. Pass it to each projector in `ProjectorOptions.SourceChecks`.
Use the application's stream identity resolver. The first check reads stream
metadata and each projector's exact target. On later checks, one metadata
read is enough if the stream, leader, connection, last sequence and message
count are unchanged. Each projector keeps its own target. `LastSourceCheckAt`
then reports when the shared read started.

On a change, the metadata read costs one extra request per stream. If the
metadata read fails, each projector tries its exact lookup within the same
timeout. The metadata step, including time in the queue, gets at most one
second or half the remaining deadline, whichever is shorter. A failed check
leaves the last successful timestamp unchanged. Direct reads can return a
replica's older result, so projectors with direct reads enabled always check
their filters.

Use `WaitForProjectionsCurrent(ctx, projectors...)` to wait for several
projectors concurrently. It shares the same targets with periodic checks,
but requires a metadata read that started during the call. A write before
the call therefore forces a new lookup if the cached target predates it.
Each projector also waits for events already delivered but still being
applied, even after deletion. The wait does not update the periodic health
observations. Without `SourceChecks`, each projector reads its own filters.
Startup target selection, `Projector.WaitForCurrent` and `CurrentTargetSeq`
always read their filters directly.

`Stalled` is true when events wait (`ObservedSeq > LastSeq`) and the projector
commits no progress for `ProjectorOptions.StallAfter` (default five minutes).
Each commit restarts `PendingFor`. Thus an idle, caught-up projector and a slow
replay that still commits are not stalled. Set `StallAfter` longer than the
live batch delay and the slowest expected commit. The projector logs each stall
state change. It does not restart itself; the application decides what to do.

### Build a componentized projection

Use `ComponentizedProjection` when related read models consume one event log
and must expose one applied sequence. Each `ProjectionComponent` keeps a
focused model, subject declaration, reducer, and snapshot codec. The projector
owns one apply barrier and the exact applied sequence. The componentized
projection routes an event only to components whose subjects match the
delivered record.

An `EventReducer` prepares an immutable `PreparedMutation` before the projector
commits any component change under its barrier. Preparation can validate,
decrypt, clone, and calculate. It must not change live model state. A prepared
commit must not fail, perform external I/O, or publish another outcome. If one
preparation fails, the projector does not change any component or advance its
sequence.

Use `NewDecodedPreparedProjector` for a prepared projection. Bind each focused
model with `BindDecodedProjectionHandle` when application code must keep narrow
typed handles. Use `WithReadBarrier` to run bounded in-memory work against one
stable component generation and its exact applied sequence.

## Snapshots and checkpoints

Snapshots are disposable replay accelerators, not authoritative event data.
Set `ProjectorOptions.Snapshots` or `ProjectorOptions.Checkpoint` to select
one restore mechanism. The constructor rejects options that set both.

A `ProjectionSnapshot` contains one or more components, and each component
contains one or more parts. A projection that implements `SnapshotProjection`
has one component with exactly one part. The component key and the part key
are both `SnapshotStatePartKey`. A `ComponentizedProjection` has one component
for each registered model, and each component has exactly one
`SnapshotStatePartKey` part.

Snapshot sources must return the requested contract ID, stream name, stream
incarnation, components, and a cutoff no newer than the startup target. The
load request lists the exact component contracts. The projector validates the
bindings again. It restores all components as one transaction, or it resets all
components and replays the retained events. Stream identity changes during
restore fail the run rather than applying state across stream incarnations.

`CaptureSnapshot` takes an apply barrier and captures every component with the
applied cutoff and stream identity. If the projector failed, capture returns
the failure. An event that failed to apply can have changed state without
advancing the cutoff. Storage, encryption, manifests, size
limits, publication OCC, and cleanup remain application-owned. An application
can keep a different storage format for single-payload projections. Checkpoint
implementations must atomically commit their derived state and cutoff, and
must implement reset/rebuild behavior for an invalid checkpoint.

## Read in bounded pages

Use `SubjectRecordsAfterPage` for potentially long subject histories. Pass the
returned `LastSequence` as the next cursor; it is an opaque stream position and
does not expose a JetStream consumer name or storage coordinate.

A page that ends early because of a deletion is normal. If messages get lost or
do not arrive in time, the call returns an error and no page. Thus `More` is
false only when the read reached the end of the history.

```go
for {
	page, err := log.SubjectRecordsAfterPage(ctx, subject, afterSeq, 500, 16<<20)
	if err != nil {
		return err
	}
	for _, record := range page.Records {
		// Decode and process the opaque bytes.
	}
	if !page.More {
		break
	}
	afterSeq = page.LastSequence
}
```

## Run durable work

`DurableWorker` runs an already configured JetStream pull consumer with bounded
concurrency, progress heartbeats, confirmed acknowledgements, delayed retry,
poison-delivery termination, and reconnect-safe fetch retries. A worker pulls
for up to `FetchMaxWait`, which also sets the shutdown handoff delay. After a
pull expires empty while no delivery is active, the worker is idle and holds
one pull request for up to 30 seconds, or for the consumer's shorter
`MaxRequestExpires`. A backlog uses only short pulls. A replica that disappears
without closing its connection can keep its idle pull for up to about 29
seconds; work assigned to it in that time waits for the consumer's `AckWait`.
It never
creates, deletes, or retires the consumer; those are application-owned
resource migrations. A worker is single-use, and handlers must honor context
cancellation and be safe under at-least-once delivery.

```go
worker, err := events.NewDurableWorker(consumer, handle, events.DurableWorkerOptions{
	MaxConcurrent: 4,
})
if err != nil {
	return err
}
return worker.Run(ctx)
```

## Logging and data safety

The framework logs through a `*slog.Logger`. A nil logger discards all
records. An application with a different logger can wrap it in a
`slog.Handler`. When a logger is supplied, the framework may emit
caller-provided subjects, projection keys, event IDs, stream identities, and
handler errors as diagnostic fields. Callers must ensure those values are
opaque operational identifiers and contain no personal data, credentials,
tokens, raw request values, or secrets. The framework does not redact caller-provided metadata.

## Constructors

Constructors panic when a required argument is missing or malformed, for
example a nil stream, a projection that is not a pointer, or an empty
component key. These are wiring errors. Constructors return an error when
options are invalid or when a check at construction fails, for example when a
snapshot stream identity cannot be resolved.

## Status

This module is an incubation surface. Its API is not yet covered by a stability
promise, and releases remain pre-1.0 while concrete applications establish the
smallest useful public contract.

## Development

Run the module tests independently:

```sh
mise test-events
```

From this directory, the equivalent standalone check is:

```sh
GOWORK=off go test ./...
```

The package-level API documentation is available through `go doc
github.com/chattocorp/chatto/pkg/events`.

## License

The module is licensed under
[`Apache-2.0`](LICENSE). Its permissive license does not imply API stability;
the module remains pre-1.0 while its public contract matures.
