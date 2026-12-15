---
type: fix
---

The `chatto init --interactive` wizard now rejects signed port numbers, empty or out-of-range URL ports, and trailing `#` characters in public and SSO issuer URLs. These inputs could produce unusable server or sign-in URLs.
