---
type: feature
---

Detect stalled projectors. `ProjectorStatus` now reports `ObservedSeq`, `LastCommitAt`, `LastCommitDuration`, `CurrentOperation`, `CurrentOperationDuration`, `PendingFor`, and `Stalled`. A projector is stalled when matching events wait and it commits no progress for `ProjectorOptions.StallAfter` (default five minutes). An idle, caught-up projector and a slow replay that still commits are not stalled. `Run` checks the newest matching stream sequence every 30 seconds, so a consumer that stops delivering also shows pending work. Set `ProjectorOptions.SourceChecks` to the same `NewProjectionSourceChecks` result for projectors on one stream to share periodic reads while the stream is idle. `Status` does not wait for the apply barrier.

Use `WaitForProjectionsCurrent` to wait for several projectors concurrently. Projectors with the same `SourceChecks` can reuse their matching targets after a fresh metadata read confirms that the stream is unchanged. A changed stream costs one additional metadata request. Single-projector `WaitForCurrent` calls still read the filters directly.
