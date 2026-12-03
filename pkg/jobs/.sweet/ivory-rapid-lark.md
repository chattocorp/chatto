---
type: feature
---

Add `Spec.NotBefore`: a job can wait until a start time before its first attempt. The job stream holds the job as a JetStream schedule message until that time, so the wait survives restarts and needs no running process. `List` and `Get` show such a job with the new `Scheduled` status and its start time in `NextAttemptAt`.
