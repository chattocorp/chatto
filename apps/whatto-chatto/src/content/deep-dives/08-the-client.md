---
title: The client
summary: How one TypeScript client keeps server data current for the web app, for bots, and for other frontends.
icon: icon-[lucide--monitor-smartphone]
---

Chatto has one client: the TypeScript package `@chatto/client`. The bundled web app uses it, the example bots use it, and a third-party frontend can use it. The package connects to one or more servers, keeps their data current, and exposes that data as reactive state.

The package does not depend on a UI framework. The web app is a SvelteKit application on top of the package. The app adds what only a user interface needs: components, routes, translated text, and UI state.

## One client for every host

ADR-111 puts the complete client into one package. Thus, a bot gets the same recovery and privacy rules as the web app.

Both `createClient()` and the experimental `createOnDemandClient()` make an isolated client instance. Each instance owns its servers, their sessions, and their background work. Each server of a client is one `Server` object with its data, its events, and its requests. A bot and the web app use the same type.

The package has its own small signal library, so that data can be reactive without Svelte. Only the optional module `@chatto/client/svelte` imports Svelte. It connects the signals to Svelte, so a component can read `store.status` like normal Svelte state.

In the repository, the package exports its TypeScript source, and each consumer compiles it with its own tool (ADR-116). The npm release contains compiled JavaScript.

## How the client keeps server data current

The client keeps a local copy of server data. The glossary calls this copy the Client Projection. The two factories select how the client gets its initial data (ADR-111).

- `createClient()` requests `SNAPSHOT`. The server sends the current state in one frame. The client keeps the standard projection current automatically.
- `createOnDemandClient()` requests `LIVE_ONLY`. The server sends no initial snapshot. The client reads the server profile, the viewer and the viewer's roles. It reads optional resources when a consumer requests them.

For example, call `server.roomList.retain()` to keep rooms and groups current. The call returns a function that releases the list. Consumers share the list until the last release. An open room or thread keeps its own access checks even after the list is released.

Both clients apply realtime events. For example, when a member joins a room with a loaded member list, the client adds the member ID and reads the member's profile. All views share one store of public profiles for each connection (ADR-101).

On reconnect, both clients ask the server to replay missed events. If replay is unavailable, the client uses its initial loading method again. It checks access and refreshes open timelines before it reports that it is connected.

Some data must disappear at a known moment: the user loses access to a room, an account is deleted, or the session ends. The client clears its own data at each such boundary and emits a boundary event. A host that keeps a copy of server data clears the copy at that event (ADR-111).

## The web app on top

The web app is a single-page application. It is built to static files and embedded in the server executable (ADR-018). It creates one client with `createOnDemandClient()`. For each server, the app retains the room list, notifications, active calls, runtime settings and custom emojis until it releases the server store. A component reads server data directly from the stores of the client.

The app keeps its own state next to each server: sidebar navigation, search sessions, scroll positions, and the voice call. This state is not in the package, because a bot does not need it.

Not all screens need live data. An admin member list or a permission table is a bounded read that the app shows as it was when loaded. For these reads, the app uses the TanStack Query library, which removes duplicate requests and keeps recent results in memory (ADR-062). The app clears this cache at the boundary events of the client.

## Optimistic UI with provisional patches

Some actions must feel instant. When you add a reaction, the app shows it before the server answers. This is optimistic UI.

Chatto does not change the loaded server data in place for this. It puts a provisional patch on top of it (ADR-048):

- Each pending action has a key for the smallest part of state that it owns, such as one message and one emoji.
- Each action gets a token. When the answer arrives late and a newer action has the same key, the old answer changes nothing.
- A failed action removes only its own patch. It does not restore the full message row, which can have changed for a different reason.
- When the client reads the row from the server again, the server data is correct, and the pending patches of that row are cleared.

## Several servers and device storage

One app can connect to several Chatto servers at the same time (ADR-025). Each server has its own session, its own stores, and its own permissions.

In the bundled web app, the URL selects the active server. The path segment `-` means the server that served the app. A host name, such as `chat.example.com`, means a different server. The app has no other "active server" variable.

The server that served the app uses a cookie session. Each other server uses bearer tokens that the app gets through a separate sign-in on that server. Only the active server keeps a WebSocket open. For the other servers, the client opens a short connection at intervals to catch up.

The list of servers that you added is the server catalogue. It stays on your device and is not synchronized through an account (ADR-074). ADR-112 makes the catalogue a part of the web app, not of the package, because a bot only needs to connect to a server. That move is not complete: the package still stores the list on the device.

A browser app can use `createBrowserAuth()` to sign in to a remote server in a popup. The app supplies its routes and chooses where to go after sign-in. The client registry owns the session. The bundled web app supplies an existing server registration ID. If an app omits the ID, the controller derives a stable ID from the server origin and the OAuth client ID. This lets the app reuse the registration after sign-out (ADR-112).

The client does not store chat data on the device (ADR-107). Messages, member lists, and notification state exist only in memory. Device storage holds the server catalogue, the authentication records, and UI preferences, such as pane widths.

A copy on disk would keep private data on the device, and each privacy boundary would need a deletion on disk. The cost of this decision is clear. After a reload, the app shows loading states until the client reads fresh data from the server.

There is one exception: the public user directory (ADR-130). The web app holds the profile of each user of a server, so that a search for a user is local and the typed text does not go to a server. To read every user again after each reload is expensive on a large server. Thus, the web app keeps these public profiles on the device, and after a reload it asks the server only for the users that changed. The copy has no presence, no messages, and no account data. The client deletes it at sign-out and when the server is removed. A bot does not load the directory unless it asks for it.

## Read the code

- [packages/chatto-client/README.md](repo:packages/chatto-client/README.md): the public API of the client, with examples for bots and browser apps.
- [packages/chatto-client/src/client.ts](repo:packages/chatto-client/src/client.ts): both factories and the parts of a client instance.
- [packages/chatto-client/src/server/storeEvents.ts](repo:packages/chatto-client/src/server/storeEvents.ts): the boundary events of a server.
- [packages/chatto-client/src/util/optimisticMutations.ts](repo:packages/chatto-client/src/util/optimisticMutations.ts): the tokens for pending optimistic actions.
- [packages/chatto-client/docs/realtime.md](repo:packages/chatto-client/docs/realtime.md): how the client uses snapshots, events, and recovery.
- [apps/frontend/src/lib/client.ts](repo:apps/frontend/src/lib/client.ts): the one client of the web app.
