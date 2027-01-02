# Changelog

## 0.2.0

### Breaking changes

- **Breaking:** `NewEffect` no longer takes a consumer, and `Effect.RunSource` and `EffectOptions.SourceConcurrency` are removed. Give effects to the new `NewEffectSource`, which hands the messages of one durable consumer to one or more effects of the same stream, and run `EffectSource.Run`. `EffectOptions.FilterSubjects` selects the subjects of an effect, and `Effect.FilterSubjects` returns them. ([#3954](https://github.com/chattocorp/chatto/pull/3954))

### Features

- Add `Handoff` and `EffectSourceOptions.Handoffs`: an effect source can also run custom handoffs, for jobs whose payload is not a reference to the source message. ([#3962](https://github.com/chattocorp/chatto/pull/3962))
- Add `Effect.Enqueue`: an application that runs its own consumer can hand one source message to an effect job, for example to set aside a message that keeps failing. ([#4150](https://github.com/chattocorp/chatto/pull/4150))

### Fixes

- Update the NATS Go client to v1.56.0. ([#3790](https://github.com/chattocorp/chatto/pull/3790))

## 0.1.0

### Features

- Add the shared durable job queue. One job stream holds JSON facts for each job, and the state of a job is the fold of its facts. Enqueue and manual retry append facts under optimistic concurrency control. A durable consumer runs the jobs with capped exponential backoff, and an in-memory projection gives the job listing with a status filter. A succeeded job leaves one fact that expires after three days. A failed job leaves one fact that stays until a manual retry, a delete, or an optional retention period. An `Effect` adapter moves an existing durable consumer onto the queue. ([#3598](https://github.com/chattocorp/chatto/pull/3598))
