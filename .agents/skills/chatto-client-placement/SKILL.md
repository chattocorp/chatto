---
name: "chatto-client-placement"
description: "Decide whether Chatto client code goes into `@chatto/client` (packages/chatto-client) or the bundled frontend (apps/frontend). Use before you add a request, store, state, helper, or protocol rule to either, or when you move code between them."
---

# Placement of Chatto Client Code

`@chatto/client` is the one Chatto client (ADR-111). The bundled frontend,
the example bots in `examples/`, and third-party bots and frontends use it. The frontend uses the
client. The client never calls into the frontend.

## Decision Procedure

Ask these questions in sequence. Stop at the first "yes".

1. **Does it show something to a person?** Translated text, toasts, sounds,
   routes, components, layout, or Svelte context: put it in the frontend.
2. **Does it talk to a server or keep server data?** Requests, sessions and
   tokens, realtime delivery, server and room data, the operations on this
   data, or a privacy or authorization boundary: put it in the client.
   Exception: the requests on the
   [Allowed Frontend API Modules](#allowed-frontend-api-modules) list stay in
   the frontend.
3. **Does it encode a protocol fact?** A token format in a message body,
   mention rules, the permission structure, or validation that mirrors the
   server: put it in the client, also when only the frontend uses it now. The
   frontend keeps only the display part, such as labels and formatting.
4. **Does only one screen or flow need the state?** Search sessions,
   highlights, editor drafts, call media, scroll positions, sidebar shape, or
   device UI preferences: put it in the frontend, in `serverUi` or
   `$lib/state`.
5. **Not sure?** Ask: "Does a bot or a different frontend need this to use
   Chatto correctly?" If yes, put it in the client.

## Allowed Frontend API Modules

The frontend calls ConnectRPC services directly only for its own screens:

- Admin tools, first-run setup, and Web Push (`$lib/api`).
- Origin cookie sign-in and account-linking flows, such as external identities
  (`$lib/api/externalIdentities.ts`). The sign-in flow uses page redirects
  and the origin's cookie session. Account linking starts a browser redirect.
  Keep OAuth request construction, popup handling and callback delivery in
  the client. The frontend supplies routes, host adapters and user feedback.
- The cross-tab session channel (`$lib/auth/sessionChannel.ts`).

Do not add other requests there.

## Mixed cases

For split features, copies of server data, protocol display rules,
client imports and exceptions, follow the [placement table and examples](examples.md).

## Related Rules

- [`packages/chatto-client/AGENTS.md`](../../../packages/chatto-client/AGENTS.md):
  how to write client code.
- [`apps/frontend/AGENTS.md`](../../../apps/frontend/AGENTS.md): how to write
  frontend code.
- [ADR-111](../../../docs/adr/ADR-111-move-client-state-into-chatto-client.md)
  and [ADR-112](../../../docs/adr/ADR-112-keep-the-server-catalogue-in-the-frontend.md):
  the decisions.
