---
type: feature
---

Operators of the standalone web app (the `chatto-client` image) can now give users a list of servers with `CHATTO_FRONTEND_SERVERS`. With `CHATTO_FRONTEND_SERVERS_LOCKED=true`, users cannot add other servers or remove the listed ones. Each listed server receives the user's IP address when the app loads, so tell your users about these connections. See [the setup instructions](https://github.com/chattocorp/chatto/blob/main/docker/README.md#standalone-frontend-preconfigured-servers) for the sign-in requirements.
