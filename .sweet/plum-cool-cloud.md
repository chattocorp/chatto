---
type: performance
---

On servers with projection snapshots enabled, the first start after this upgrade replays the full event log to rebuild the content view. Later upgrades that change only unrelated event types can reuse the snapshot and start faster.
