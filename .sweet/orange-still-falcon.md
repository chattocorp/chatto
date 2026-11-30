---
type: feature
---

The web app now loads the profiles of all users on a server after it connects, so names and avatars appear without a delay. Servers with more than 20,000 users keep on-demand loading. `@chatto/client` hosts can enable the same behavior with the new `loadUserDirectory` option, which is off by default.
