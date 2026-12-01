---
type: performance
---

A server now discovers its Neighborhood when someone reads it and the cached result is out of date, not on a timer. An idle server no longer contacts other servers or checks its Neighborhood every five seconds. The first read after the cached Neighborhood is one hour old still shows the old result while the server refreshes it.
