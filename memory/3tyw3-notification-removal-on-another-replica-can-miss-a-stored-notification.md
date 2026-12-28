---
data:
  kind: gotcha
  tags:
    - notifications
    - replicas
id: 3tyw3
title: Notification removal on another replica can miss a stored notification
---

The notification worker shares one durable consumer between all replicas. Its next delivery can run on a replica whose `NOTIFICATIONS` projection does not yet have the notification that another replica stored for the previous fact. A handler that selects rows to remove from that projection then finds nothing and acknowledges, and nothing repeats the removal.

Wait for the projection before you select rows to remove. `removeForRecipient` and `removeMatching` in [notification_occurrence_model.go](../cli/internal/core/notification_occurrence_model.go) do this. `TestNotificationRemovalWaitsForOtherReplicas` in [notification_consumer_test.go](../cli/internal/core/notification_consumer_test.go) covers it.
