---
data:
  kind: gotcha
id: 2faj3
title: ServerContentView requires Prepare for fallible component updates
---

When an Apply method starts validating facts, check its registration in [projection wiring](../cli/internal/core/projection_wiring.go). The infallible adapter panics if Apply returns an error during commit. Validate in Prepare before any component changes. Exercise malformed input through the view, as in [the duplicate emoji test](../cli/internal/core/custom_emojis_test.go).

If Prepare reads a remote service, return its temporary errors through `events.Retryable`. Any other error stops the server. See [the key store outage test](../cli/internal/core/key_store_outage_test.go).
