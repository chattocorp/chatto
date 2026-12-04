---
type: breaking
---

**Breaking:** `New` rejects a job stream without message schedules (`AllowMsgSchedules`, NATS Server 2.12.0 or later). Set `AllowMsgSchedules` and `AllowRollup` on the job stream. NATS does not let a stream update disable message schedules, so this change is one way for each stream.
