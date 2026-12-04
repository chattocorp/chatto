---
type: feature
---

When Authling allows unregistered clients, a local development app can sign in with a client ID of `http://localhost` and optional callback and scope parameters. Authling reads the metadata from the client ID, accepts an HTTP loopback IP callback, and asks for consent each time. Discovery reports the feature as `localhost_client_id_supported`.

During a rolling upgrade, wait for all Authling replicas to finish upgrading before using localhost sign-in. Older replicas reject these requests.
