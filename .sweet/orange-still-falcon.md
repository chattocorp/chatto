---
type: feature
---

The web app now loads the profiles of all users on a server after it connects. Names and avatars appear without a delay, and the quick switcher finds every user on the server, also a newly added user that you share no room with. The quick switcher sends nothing that you type to the server. Servers of an earlier release with more than 20,000 users keep on-demand loading. `@chatto/client` hosts can enable the same behavior with the new `loadUserDirectory` option, which is off by default.
