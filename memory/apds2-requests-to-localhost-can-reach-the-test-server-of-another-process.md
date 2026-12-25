---
data:
  kind: gotcha
  tags:
    - testing
    - webhooks
id: apds2
title: Requests to localhost can reach the test server of another process
---

A test server from `httptest.NewServer` listens only on `127.0.0.1`. The [webhook client](../cli/internal/core/linkpreview/ssrf.go) tries the addresses of `localhost` in the order of the resolver, and `::1` is often first. If another process uses the same port on `::1`, that process gets the requests. The test then fails at random, more often when many test processes run at the same time. In the log, the first delivery attempts fail with `http_error`, although the handler of the test never returns an error status.

If a test needs a `localhost` URL, use `newLocalhostServer` in [bot_webhooks_test.go](../cli/internal/core/bot_webhooks_test.go). It listens on the address that the client tries first. Do not replace `127.0.0.1` with `localhost` in the server URL.
