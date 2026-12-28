---
data:
  kind: gotcha
  tags:
    - accounts
    - deletion
id: wsdc9
title: Account cleanup can lose the projected avatar and bot flag
---

In [UserProjection](../cli/internal/core/user_projection.go), the key-shredding request replaces the profile with an ID, so a later lookup cannot distinguish a bot. The account and avatar deletion facts remove the current avatar reference. For a retry, read avatar storage references from retained user facts and let credential usage cleanup handle an absent record. See [TestAccountDeletionCleanupJobRecoversRequestDuringGrace](../cli/internal/core/user_deletion_test.go).
