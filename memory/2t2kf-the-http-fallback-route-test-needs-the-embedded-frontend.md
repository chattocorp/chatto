---
data:
  kind: gotcha
  tags:
    - testing
id: 2t2kf
title: The HTTP fallback route test needs the embedded frontend
---

In a fresh checkout, every route in [TestFrontendFallbackAllowsRoutesWithReservedPrefixNames](../cli/internal/http_server/frontend_test.go) can return HTTP 500. Check the test output for a missing `200.html`. The [fallback handler](../cli/internal/http_server/frontend.go) reads that file from the frontend embedded at compile time. Run `mise build-frontend` before you run the HTTP server tests again.
