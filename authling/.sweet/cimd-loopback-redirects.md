---
type: feature
---

CIMD clients can use plain-HTTP redirect URIs on loopback hosts, such as `http://127.0.0.1/callback`, on any issuer. Native apps, command-line tools, and local development servers can now sign in against a production issuer with a Client ID Metadata Document. Any local application can use the same client ID, so the consent page shows the redirect host and a warning for these requests, and Authling asks for consent each time instead of reusing a stored grant.
