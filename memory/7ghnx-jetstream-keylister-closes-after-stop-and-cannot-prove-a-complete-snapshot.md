---
data:
  kind: gotcha
id: 7ghnx
title: JetStream KeyLister closes after Stop and cannot prove a complete snapshot
---

The Chatto presence exporter used to call `Stop` after it drained `ListKeysFiltered`. In nats.go v1.56.0, the lister stops its watcher before it closes the keys channel. A second stop can return `nats: invalid subscription` and fail a successful scrape. The channel also closes if the watch ends early.

For a complete inventory, use [core.VisitKVSnapshot](../cli/internal/core/kv_filtered_watch.go). It waits for the nil entry and reports an error if the channel closes first. Check normal completion with [TestPresenceSnapshot](../cli/internal/exporter/server_test.go) and interrupted reads with [TestPushReconciliationRequiresCompleteSnapshots](../cli/internal/core/push_subscription_cleanup_test.go).
