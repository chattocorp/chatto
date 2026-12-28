---
data:
  kind: gotcha
  tags:
    - accounts
    - events
id: svpkd
title: Preserve account encryption keys after uncertain EVT writes
---

An append helper can return an error after the batch commits. The acknowledgement can be lost, or the request can end while the helper waits for a projection. Delete account encryption keys only if the batch definitely did not commit. See `userBatchResult` in [user_events.go](../cli/internal/core/user_events.go). Verify with `TestAdminCreateUserCancelledAfterCommit` in [user_creation_replay_test.go](../cli/internal/core/user_creation_replay_test.go). It cancels the request after publication and reads the encrypted account on a fresh replica.
