# ADR-140: Configure HSTS at the Reverse Proxy

**Date:** 2026-12-26

## Status

Accepted.

## Context

HTTP Strict Transport Security (HSTS) tells browsers to use HTTPS for a host
for a specified time. The policy covers all paths and ports on that host.
It can also cover subdomains. A browser can keep enforcing the policy after
the operator moves Chatto or changes the proxy configuration.

An HTTPS address in `webserver.url` tells Chatto its public address. It
does not tell Chatto which other services share the host or how long the
operator can guarantee HTTPS for them.

## Decision

The operator configures HSTS at the reverse proxy that terminates TLS.
The proxy sends one `Strict-Transport-Security` header on HTTPS responses,
including errors that the proxy generates. The operator chooses `max-age`
and decides whether to include subdomains.

Chatto sends no HSTS header, even with its built-in TLS support. We ruled
out enabling HSTS automatically for HTTPS addresses with an opt-out setting.
That would let one application set a policy for the whole host and could
duplicate a header that the proxy already sends.

## Consequences

The operator can apply one policy to all services on the host. Deployments
that use only Chatto's built-in TLS get an HTTP redirect, but browsers can
still send the first request over HTTP. Operators who require HSTS must
provide it at the proxy.

See [RFC 6797, sections 7.1 and 8.3](https://www.rfc-editor.org/rfc/rfc6797.html)
and [issue #227](https://github.com/chattocorp/chatto/issues/227).
