---
data:
  kind: gotcha
  tags:
    - nats
    - cli
id: xrr36
title: Require the end marker for complete encryption key scans
---

An interrupted key listing can look like an empty or partial store. In nats.go v1.56.0, KeyValue.Keys can return the entries received before the watcher closed without reporting an error. For [key inspection](../cli/cmd/keys_inspect.go), use WatchAll and require the nil entry that marks the end of the initial values. A closed channel or expired context must fail the scan. Verify with [TestKeyScanRequiresCompletion](../cli/cmd/keys_inspect_test.go).
