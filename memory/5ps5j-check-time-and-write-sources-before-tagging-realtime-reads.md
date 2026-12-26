---
data:
  kind: lesson
  tags:
    - realtime
    - client
id: 5ps5j
title: Check time and write sources before tagging realtime reads
---

An unchanged event position does not guarantee an unchanged ConnectRPC response. A cooldown can expire while the client is offline. For each new field in a tagged response, identify the write or deadline that invalidates it. If the checkpoint cannot detect the change, withhold the tag. Test the change before updating the descriptor fingerprint in [TestRealtimeReadCoverage](../cli/internal/connectapi/realtime_consistency_test.go).
