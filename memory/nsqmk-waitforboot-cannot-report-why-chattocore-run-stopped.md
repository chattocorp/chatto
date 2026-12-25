---
data:
  kind: gotcha
  tags:
    - core
    - cli
id: nsqmk
title: WaitForBoot cannot report why ChattoCore.Run stopped
---

[WaitForBoot](../cli/internal/core/core.go) observes readiness or cancellation. If a service fails, the service group cancels the boot wait or the subsequent call to SeedDefaultRooms. Only the group result has the first failure. In [chatto run](../cli/cmd/run.go), wait for the group before closing NATS, and compare the result with the signal context. A client can return a wrapped cancellation while the signal context is still active. Verify both cases with [TestRunServerServices](../cli/cmd/run_test.go).
