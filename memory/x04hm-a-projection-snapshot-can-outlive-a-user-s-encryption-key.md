---
data:
  kind: gotcha
id: x04hm
title: A projection snapshot can outlive a user's encryption key
---

A shredding request after the snapshot cutoff can destroy a key before the next start. Restore runs before the projector sees that request. In [mentionables](../cli/internal/core/mentionables_projection_snapshot.go), validate that the snapshot contains the login's key event. If the configured resolver returns `ErrKeyNotFound`, skip the login as cold replay does. Reject a missing key event or a key service failure. Test with a fresh resolver so a cached key cannot hide the failure. See [TestMentionablesSnapshotBeforeAccountDeletionRestoresAfterPhysicalShredding](../cli/internal/core/mentionables_projection_test.go).
