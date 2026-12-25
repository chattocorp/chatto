---
data:
  kind: gotcha
  tags:
    - projections
    - snapshots
id: 173xm
title: An EVT envelope in one snapshot invalidates the whole content view for unrelated event changes
---

The [schema fingerprint](../cli/internal/core/projection_snapshot_contract.go) follows every message field, including every alternative in a `oneof`. An EVT envelope in a nested row makes every event schema part of the [content view contract](../cli/internal/core/server_content_view.go). Keep only the values the component needs, as in the [encrypted login row](../cli/internal/core/mentionables_projection_snapshot.go). Check the dependency with [TestProjectionSnapshotsDoNotReachEventEnvelope](../cli/internal/core/projection_snapshots_test.go) and compare restored reads with [TestProjectionSnapshotsMatchReplay](../cli/internal/core/projection_snapshot_replay_test.go).
