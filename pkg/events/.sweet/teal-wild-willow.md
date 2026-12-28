---
type: fix
---

`CaptureSnapshot` now returns the projector failure if an event failed to apply. Previously, a snapshot could include changes from a failed event with the cutoff of the previous event.
