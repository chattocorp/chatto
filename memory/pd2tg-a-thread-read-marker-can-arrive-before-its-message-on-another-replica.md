---
data:
  kind: gotcha
id: pd2tg
title: A thread read marker can arrive before its message on another replica
---

The read index watches RUNTIME_STATE independently of the room timeline. A missing event can mean that the timeline is behind. Before you replace an unresolved thread marker, wait for the timeline to catch up and check the event again. Keep the revision of the exact key for the conditional write, even when the shared room (`.all`) or server (`.all.all`) marker supplies the newer position. See [storedThreadPosition](../cli/internal/core/threads_state.go) and [TestReadStateModel_WaitsForThreadMarkerAheadOfTimeline](../cli/internal/core/read_state_model_test.go).
