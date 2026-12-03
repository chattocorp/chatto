---
type: feature
---

A configured client with a plain-HTTP redirect URI on a loopback IP address, such as `http://127.0.0.1/callback` or `http://[::1]/callback`, can now use that URI on any port, as RFC 8252 permits for native applications. A local application or development server no longer needs a fixed port. Redirect URIs on `localhost` and all other redirect URIs still must match exactly, including the port.
