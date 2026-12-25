---
type: feature
---

`Retryable` marks an error from `Prepare`, or from `Apply` before its first change, as temporary. The projector then tries the same event again for up to one minute before it fails, and reports the new operation `ProjectorRetrying` during the pauses.
