# Chatto client

`@chatto/client` is the client for Chatto 0.5 servers. It connects to one or
more servers, keeps their data current through the realtime API, and exposes
that data as reactive state. It also has the requests and the message loop
that bots and integrations use. It keeps server data only: state of a host's
UI belongs to the host. It has no dependency on a UI framework. The bundled
Chatto frontend, Botto, and the Runling bot example use it.

Install with `npm install @chatto/client`. The npm package contains ES modules
and TypeScript declarations, including generated protocol types. Use Node.js
22 or later for bots. Svelte is optional; install Svelte 5 when you use
`@chatto/client/svelte`. Module paths can change before 1.0.

## Clients and servers

A client is an isolated set of servers with their realtime transports and
background work. Create one client for each independent host. A process can
have several clients, and each client can connect several servers:

```ts
import { createClient } from '@chatto/client';

const client = createClient();
process.on('SIGTERM', () => client.close());
try {
  const eu = client.connect({ serverUrl: 'https://eu.example', apiKey: euKey });
  const us = client.connect({ serverUrl: 'https://us.example', apiKey: usKey });
  await Promise.all([
    eu.run((ctx) => ctx.reply(`Hello from EU, you said: ${ctx.message.body}`)),
    us.run((ctx) => ctx.reply('Hello from US'))
  ]);
} finally {
  // Close every server and stop all background work.
  client.close();
}
```

`connect()` adds a server with a fixed bearer token, such as a bot API key,
and returns it. The token is kept only in memory: it is never renewed or
written to device storage. `client.server(id)` returns a server that the
client has. Both return the same `Server` type: the server's data, events, and
requests are one object.

`server.reportPresence()` shows the account as online while the server is
open: once the server accepts the key, the client sends a presence heartbeat
every 30 seconds. After `close()`, the account shows as offline within 60
seconds. It never changes the account's saved presence choice.

### Answering messages

`server.run(handler)` waits until the server accepted the key, also while
the server is unreachable, then calls `handler` for each message addressed to
the viewer (the account of the key). By default, these are direct messages,
mentions of the viewer by name, and replies to the viewer's messages. Role,
`@here`, and `@all` mentions are separate reasons (`role_mention`,
`here_mention`, `all_mention`) that you enable with `reasons`. Messages are
handled in order. The handler receives a context:

```ts
await server.run(
  async (ctx) => {
    ctx.message; // the addressed message: id, roomId, threadRootId, authorId, body, reasons
    const thread = await ctx.readThread(); // messages with `fromViewer`
    await ctx.withTyping(async () => {
      await ctx.reply(await answer(thread.messages));
    });
    await ctx.addReaction('eyes');
  },
  {
    signal, // stops the loop; without it, the loop stops when the server closes
    reasons: ['mention', 'direct_message'], // default: also 'reply'
    onStatus: (status) => console.log(status.state),
    onError: (error) => console.error(error) // keep running after a failure
  }
);
```

`ctx.signal` aborts when the loop stops for any reason; pass it to
your own cancellable work. `ctx.conversationKey` scopes a conversation to the
viewer, room, thread, and sender. `ctx.refreshTyping()` refreshes the typing
indicator once.

`run` resolves when `signal` aborts or the server closes. It rejects when
the server rejects the key or does not support this client, and, without
`onError`, with the first failure of the handler.

### Message UI (GenUI)

Use the `ui` builders or pass a plain `{ version: 1, root: ... }` document.
`validateGenUI(input)` checks an object or JSON text. The client also checks
each document before sending or exposing it. An invalid document fails as a
whole. Treat all text as plain text.

#### Publish and receive clicks

[Poll Bot](https://github.com/chattocorp/chatto/tree/main/examples/poll-bot) is a runnable example with shared voting buttons, personal results and vote changes.

The author needs `genui.publish`. This example shows a personal confirmation.
Use the same server connection for both handlers.

```ts
import { createClient, ui } from '@chatto/client';

const client = createClient();
const server = client.connect({ serverUrl: 'https://chat.example', apiKey: 'replace-me' });
const menu = ui.document(
  ui.stack(
    ui.text('Lunch?', 'heading'),
    ui.row(ui.button('Soup', { id: 'soup' }), ui.button('Salad', { id: 'salad' }))
  )
);

try {
  await server.run({
    async onMessage(ctx) {
      if (ctx.message.body !== '/lunch') return;
      const result = await ctx.reply('Lunch? Soup or salad?', { ui: menu });
      if (result.publication?.status !== 'available') {
        // The text was posted. Keep its ID for recovery instead of posting again.
        return;
      }
    },
    async onInteraction(ctx) {
      const { action, actorId } = ctx.interaction;
      if (action.id !== 'soup' && action.id !== 'salad') return;
      const confirmation = ui.document(ui.text('You chose ' + action.id));
      await ctx.ui.setPersonal(actorId, confirmation, { signal: ctx.signal });
    }
  });
} finally {
  client.close();
}
```

The original `server.run(onMessage)` form still works. For a synchronous
listener use `server.onInteraction(listener)` and call its return value to
unsubscribe. The interaction contains the authenticated actor, room, original
message, time, clicked view and action with optional `action.data`. Use
`interaction.id` to deduplicate before counting votes. Check the message,
choice and poll state in your application. A view can change after a click.

`createMessage`, `prepareMessage`, `postMessage` and `reply` accept `{ ui }`.
Pass `''` for the body to send UI alone. Optional fallback text must fit one
message of at most 8,000 Unicode code points. Include it for search and
older clients, which can display a UI-only message as deleted. A send with UI returns publication status alongside the usual ID or
IDs. On older servers the status can be `unsupported` even though the text
was sent.

Use `server.messageUI({ roomId, messageId })` for an existing message.
`ctx.ui` already targets the original message. The stateless client from
`createApi` has the same request methods without subscriptions.

- `setShared(document, { expectedRevision: null })` attaches UI to a message without it. `clearShared()` clears that view.
  `setPersonal(userId, document)` replaces one reader's view.
  `clearPersonal(userId)` restores their shared view. `remove()` deletes the snapshot. Use `expectedRevision: null` to attach again.
- `update([{ document: menu }, { userId, document: null }])` replaces the
  shared view and clears one personal view in one write.
- Changes read the current revision first unless you pass `{ expectedRevision }`.
  For a computed update, call `getPublication()` **before** computing the
  views and pass its revision. On a conflict, read again and recompute.
  The client never retries a write automatically.
- If a post reports `unavailable`, check `getPublication()` first. The first
  write or a later metadata read can fail. A retry can also follow removal.
  A missing attachment returns `undefined` from `getPublication()`.
  For `unavailable`, reconstruct **all** views from your application state
  in one update with `expectedRevision: publication.revision ?? null`.
  Null requires an absent snapshot. A missing snapshot can also mean deliberate removal. Do not recreate it automatically.

#### Forms

Check for `genui` in `ListFeatures`. Compose a form with
`ui.form('feedback', ui.textarea('notes', 'Notes'), ui.button('Send', { id: 'send', submit: true }))`.
Use `ui.input` for one line. Ordinary buttons send no values.

Use `ui.section(title, ...children)` to group related controls. Put repeated
alternatives in `ui.fieldGroup(label, ...fields)` inside a form. You can append
one ordinary button such as `ui.button('Add option', { id: 'add' }, { variant: 'quiet', icon: 'plus' })`.
Use `ui.actions(...buttons)` for the final action bar. These layouts preserve
form identity. `ui.heading(text)` builds a standalone heading.

Show status with `ui.badge('Ready', 'success')` and details with
`ui.keyValueList({ label: 'Owner', value: 'Design' })`. Use
`ui.progress('Uploading')` while the total is unknown and
`ui.progress('Uploading', { value: 3, max: 8 })` once known.
Use `ui.meter` for measurements such as vote counts.

Inside a form, use `ui.choice('day', 'Day', options, { appearance: 'select' })`
for a dropdown. Omit the settings for radio buttons. Each option has a
stable string `value` and a visible `label`. Use `ui.checkbox('notify', 'Notify me')`
for an independent toggle. Only submit buttons send the chosen ID or
`'true'` for a checked box. Unselected and unchecked fields send `''`.
The [draft contract](../../schema/genui/v1/README.md#selection-fields) lists the limits.

For a mounted view, call `handle.edit(form, field, value)` on input.
Subscriptions share a live `state.edits` map across the original and its echoes.
Edits notify listeners with the same state object. If your UI compares
references, pass a fresh object such as `{ ...state }` to it on each notification.
Read individual keys for reactive field bindings. Copy the map if you need
a snapshot. A replacement view gets its own map of surviving edits.
Read `genUIValues(form, state.edits)` and pass the result as `values` in
`handle.submit(view, actionId, { values })` only for submit buttons.
The client retains edits in memory across replacements with the same
nonempty `state.instanceId` and field identities. Removing and reattaching
UI starts a new instance, even if the form names match. A reload drops edits.

In `onInteraction`, read `interaction.submission?.formId` and
`interaction.submission?.values` separately from `interaction.action.data`.
Treat all submitted values as private user input. Never log an interaction
or a raw event passed to `onError`.

#### Read and submit

Use the original ID (`echoOfEventId` for echoes). Mount when the message
has UI. Keep any fallback text. Only render an available view.

```ts
import type { Server, GenUIView, MessageUITarget } from '@chatto/client';

export function mount(
  server: Server,
  target: MessageUITarget,
  render: (view: GenUIView, activate: (actionId: string) => Promise<void>) => void,
  clear: () => void
) {
  const handle = server.messageUI(target);
  return handle.subscribe((state) => {
    if (state.status !== 'available') return clear();
    render(state.view, async (actionId) => {
      await handle.submit(state.view, actionId);
    });
  });
}
```

Call the returned function on unmount. Use `await handle.get()` for a single
read. The subscription emits `loading`, `available`, `unavailable`, `removed`,
`unsupported` or `error` with the original error. Drop old controls on any
non-available state. On an ordinary refresh, the previous view stays available.
Preserve focus when the view stays the same. Offer
`handle.refresh()` to retry a failed subscription read.
For renewable sessions, use `server.onReset` to remount with new handles when
`privacy` is true. Fixed API-key handles survive snapshot resets.

Disable actions in archived rooms and respect disabled buttons. Catch
submission failures in the activation handler. A stale action refreshes
mounted views. Ask the user to click again. Each submission generates a UUID.
Only reuse `{ idempotencyKey }` for the same click after an uncertain result.
A successful submission returns an interaction ID. Delivery is best effort.
An offline application can miss it. Stop waiting after a short timeout and
say that the application did not respond.

### Events, status, and state

- `server.consumeEvents({ signal, onEvent, onStatus })` handles every
  realtime event in order. `run` uses it. `onEvent(event, { signal })`
  receives a signal that aborts when the loop stops for any reason, for
  example when the server ends the session. Up to 1000 received events wait
  for a slow handler; beyond that, they are dropped and a gap is reported.
- `onStatus` receives `connecting`, `ready`, and `reconnecting`. A `ready`
  status with `gap: true` means that events can be missing, for example
  because the server could not resume the stream after a reconnect. While
  `run` waits for the server, a `connecting` status with an `error` reports
  each failed attempt, for example an unreachable server.
- A server that `connect` added receives events from its creation, also
  before `ready()` resolves, and keeps them for the first `consumeEvents` or
  `run` call. A later call reports a gap first.
- `onEvent(listener)` and `onSnapshot(listener)` receive events and projection
  resets directly, without a loop.
- The server's data is reactive: for example `roomList.rooms`,
  `notifications.occurrences`, `projection.users`, and `rooms.messages(id)`
  for a paged, live room timeline.

### Resource lifetimes

`createClient()` keeps the standard projection current automatically.
The experimental `createOnDemandClient()` takes the same options and returns
the same client type. Call `retain()` on each resource you need.

| Retain on the server | Read                                                               |
| -------------------- | ------------------------------------------------------------------ |
| `roomList`           | `roomList.rooms` and `roomList.roomGroups`                         |
| `activeCalls`        | `projection.activeCalls`                                           |
| `serverState`        | `projection.serverState` (message of the day and runtime settings) |
| `customEmojis`       | The custom emoji catalogue and its `status`                        |
| `notifications`      | Notification occurrences and counts                                |

```ts
import { createOnDemandClient } from '@chatto/client';

const client = createOnDemandClient();
const server = client.connect({ serverUrl, apiKey });
const release = server.notifications.retain();

// Read the reactive occurrences, unreadNotificationCount, loading and error.
// When this consumer no longer needs notifications, call the function once.
release();
```

The first consumer starts a read at the latest realtime boundary, or waits
for catch-up if there is no boundary yet. Consumers share updates across reconnects.
The last release clears the resource and stops automatic reads. Calling the same release function again is safe.
Catch-up retries the connection if a retained directory, active calls,
runtime settings or notifications read fails. The emoji catalogue handles
errors separately. After connection, a first read started by `retain()`
sets `error` on failure and keeps the connection open. Call
`server.notifications.fetch()` to retry immediately. Without a consumer, an
explicit fetch loads the list once and automatic updates stay off. Reading a
property never starts a request. With `createClient()`, releasing
a consumer leaves automatic updates enabled.

The server profile and viewer remain current. Opening a room or thread
loads that room’s access state independently. You can release the room
list and keep using the room. Check `roomList.hasLoaded` before treating
an empty list as an empty server. Calls and runtime settings expose
`loading` and `error` on their handles. A new retain after the last release
retries a failed load. Use `loadUserDirectory` for a complete user directory.

`createClient()` requests a protocol 4 `SNAPSHOT`. `createOnDemandClient()`
requests `LIVE_ONLY`, even when you retain resources before connecting.
Both factories resume from the last confirmed cursor when possible.
If replay is unavailable, the on-demand client rebuilds retained data
with reads at the new event boundary. `onSnapshot` reports the projection
reset before those reads finish. Wait for the connected status to use
the repaired timelines. The next ready status reports any event gap.

### Live timelines and room stores

`rooms.messages(roomId)` and `rooms.thread(roomId, rootId)` return a live
timeline. The timeline reads its latest page when you first get it. Realtime
delivery then adds new messages and applies edits and deletions, so a host
does not read the thread again for each change.

- `isCurrent` is true when the latest page loaded and no read or reconnect
  reload is pending. `events` then has the latest messages.
- `needsLatestWindow` is true when the timeline shows history or the latest
  read failed. A pending jump or reconnect read can make `isCurrent` false
  while `needsLatestWindow` stays false and the latest rows remain visible.
- `loadError` has the error of a failed read, or of lost room access. Call
  `restoreLatestWindow()` to read again after a failed read.
- `olderPageError` and `newerPageError` have the error of a failed
  `loadMore()` or `loadNewer()` call. Call the method again to retry.
- By default, the client keeps the stores of the 10 most recently used rooms
  (timeline, file list, pin list, and member list) and the 20 most recently
  used threads.
  A call to `rooms.messages`, `rooms.files`, `rooms.pins`, or `rooms.members`
  uses the room; a call to `rooms.thread` uses only the thread. The client
  disposes the stores of older ones; the next call returns a new store, which
  reads again. Do not use more rooms or threads at the same time. To keep
  more, set the client option `keepRecent`, for example
  `createClient({ keepRecent: { threads: 50 } })`.
- A disposed timeline gets no more updates and is never current. If you keep
  a timeline across a long wait, for example until `isCurrent`, also stop when
  `isDisposed` becomes true, and get the timeline again.

Use `readThread` instead when you need one snapshot and no live updates.

`rooms.members(roomId)` returns a member store without starting a directory
scan. Call `store.loadRoomMembers(roomId)` when a consumer needs the full list;
the server store defers this request until room access is known. Use
`members.searchMembers(query)` for bounded suggestions without loading the full
list. An empty query returns a bounded page of suggestions. Recovery refreshes
only explicitly requested directories.

For rendered mentions, call `members.retainMentions(handles)` and release the
returned subscription when the content leaves the view. Read `mentionMembers`
for current profiles. These shared, room-scoped lookups search only matching
pages and do not request the full directory. Missing handles stay plain text.
Access and membership changes discard cached matches and fence older reads.

### Readiness and failures

- `ready()` rejects when the server rejects the key, when the server is
  unreachable or fails, or when the server release does not support this
  client. The server retries in the background; call `ready()` again to
  wait for the next attempt. `run()` waits through these retries.
- `sessionEnded` becomes true when the server rejects or revokes the key.
  `realtimeUnsupported` becomes true when the server does not support this
  client's realtime protocol. In both cases no events arrive, and the event
  loops reject; close the server.
- A server that `connect` added keeps a persistent WebSocket, also in a
  client with one selected live server.
- `server.close()` removes the server from its client and stops its realtime
  delivery. Requests in flight fail, even when the server applied them, and no
  new requests are sent. When the last server that `connect` added closes,
  the client stops its timers, so a Node host can exit.

### Requests

A server and a stateless `Api` have the same request helpers. Each
request has a ten-second timeout. A read that fails on the network is repeated
up to two times within this timeout. A write is not automatically retried; a
failed write can still have reached the server.

| Helper                                             | Does                                                                        |
| -------------------------------------------------- | --------------------------------------------------------------------------- |
| `getMessage({ roomId, messageId })`                | Reads one message, including attachment metadata without download addresses |
| `createMessage(destination, body, { inReplyTo })`  | Sends one message; returns its `id`                                         |
| `prepareMessage(destination, body, { inReplyTo })` | Prepares one logical send for explicit retries                              |
| `postMessage(destination, body)`                   | Sends text of any length, in parts of 8000 code points                      |
| `reply(message, body)`                             | Posts in the message's thread with a reference to it                        |
| `readThread(location, { after, limit })`           | Reads a thread; `after` reads only newer messages                           |
| `readAttachment({ roomId, attachmentId }, opts)`   | Reads a file; `maxImageSize` resizes images on the server                   |
| `refreshTyping(destination)`                       | Refreshes the typing indicator once                                         |
| `withTyping(destination, work)`                    | Shows the typing indicator while `work` runs                                |
| `addReaction({ roomId, messageId }, emoji)`        | Reacts to a message                                                         |
| `addressedMessage(event, { reasons })`             | Recognizes an event as a message to the viewer                              |

Request helpers take `{ signal }` as their last argument. A prepared operation
takes it in `send({ signal })`. `postMessage`, `reply`,
and `ctx.reply` return the `ids` of the new messages. Other helpers are
`conversationKey`, `replyDestination`, `withTyping` and `startTyping` for
custom typing updates, and `createDeliveryTracker` for replay filters.

For a final reply, await `withTyping(destination, work)` before posting the
message. The helper stops its timer and waits for any pending refresh, with
a two-second request timeout. This prevents a successful refresh from arriving
after the message and restoring the typing indicator.

Message bodies can contain emoji shortcodes, such as `Hello :wave:`. The
server keeps this text. Clients choose how to display it. For custom renderers,
`@chatto/client/messaging/emojiShortcodes` exports `resolveEmoji(name)` for
case-sensitive built-in names and `emojiShortcodes(text)` for source ranges
with Unicode or unknown results. Tags beside Unicode letters, numbers, combining
marks, or underscores stay literal. `emojiShortcodeQuery(textBeforeCursor)`
reads a partial name with the same opening boundary for autocomplete. Parse
Markdown first and scan only prose; leave code and URLs unchanged. Custom emoji
assets are not supported yet.

Skin-tone shortcodes use Slack syntax: `:thumbsup::skin-tone-4:` displays as
👍🏽. Tones range from 2 (light) to 6 (dark). Supported mixed-tone pairs use two
numbers in one suffix, such as `:couple::skin-tone-2-6:`. Unsupported combinations
stay literal. Reaction APIs take the same name without the surrounding colons.
Older servers can reject these reaction names; no connection-floor increase is
required. Existing names and Unicode message content remain unchanged.

`emojiNameFromUnicode(emoji)` returns a stable reaction name for a selected
Unicode emoji, including its tone. Unknown sequences return `undefined`.
Use this helper for new selections; keep existing reaction names unchanged.

`mise codegen-emoji` builds the client tone map, server map, and converter map
(`tools/emoji-map.json`) from gemoji and the bundled Unicode Emoji 15.0 data.
Converters should look up complete names in this map rather than append a
modifier to a base glyph. The generated maps require no network calls at runtime.

For a send that needs retry safety, retain the prepared operation:

```ts
const send = server.prepareMessage(destination, 'Hello');
const { id } = await send.send({ signal });
// After a lost response, call send.send() again with the same operation.
```

Each prepared send allocates one UUID. Exact retries use that key and the same
arguments. The UI message API also exposes `prepareMessage(input)` and retains
uploaded attachment IDs. Prepared sends stay in memory. They stop retries at
30 minutes from the first post attempt and throw `MessageSendExpiredError`.
Check the original result before starting a new send. Retry safety requires
all serving replicas to support message-create idempotency; older servers can
ignore the key. `postMessage` and `reply` can send multiple parts; retrying the
whole helper starts new sends for those parts.

For a server with renewable credentials, a privacy reset invalidates retained
sends. Their next `send()` throws `StaleResponseError` without posting again.
Check the original result before starting a new send. Fixed-token sends remain
valid across privacy resets, but cannot send after the server is closed.

For any other request, `service(Service)` creates a typed Connect client with
the server's authentication. `@chatto/client/types` has the protocol's
messages and services, and `@chatto/client/types/admin` the administration
API:

```ts
import { UserService } from '@chatto/client/types';

const { user } = await server.service(UserService).getUser({
  target: { case: 'userId', value: authorId }
});
```

### Stateless requests

`createApi` makes requests without a realtime connection or retained state,
for example in a webhook handler, or for work that can continue after a
server closes:

```ts
import { createApi } from '@chatto/client';

const api = createApi({ serverUrl, apiKey });
const { viewerId } = await api.ready({ signal }); // read once, then reused
await api.reply(message, 'Done', { signal });
```

It uses Connect JSON, rejects redirects, and loads no stores. Pass
`viewerId` when the host already knows the account of the key, for example
from `server.ready()`; `ready()` then sends no request.

### Debug output

Debug output is off outside browsers. Call `setDebugLogging(true)` to write it
to the console.

## Privacy

Requests contact only the configured servers. Each server receives the host's
IP address, its credentials, and the request data. The client does not log
tokens or message content. The client removes its copies of private data at
authentication, authorization, and privacy boundaries, and reports these
boundaries to the host; see [State of the host](#state-of-the-host).

## Applications with a UI

An application creates one client with device storage and the origin server,
starts its runtime, and reports the server that the user looks at. Only that
server keeps a persistent WebSocket; the others catch up by polling:

```ts
import { createClient } from '@chatto/client';

export const client = createClient({
  storage: 'device', // restore and keep the server catalogue and sessions
  originServer: true, // the page's own server uses its cookie session
  liveServers: 'selected'
});

client.start(); // pair each start() with a stop(), for example on unmount
client.setActiveServer(serverId);
const server = client.server(serverId);
```

A process can have one client with device storage and one for the origin
server.

If a host fetches discovery before `registry.addServer`, pass that response as
`serverInfo` in the third argument to avoid another startup request.
`server.serverInfo.init()` shares an in-flight discovery request. After it
settles, read `server.serverInfo.discovery` for the response, or `null` on
failure. A later call makes a fresh request.

### Native storage and browser sign-in

Native hosts can pass `persistence: ServerRegistryPersistence` to `createClient`
instead of `storage: 'device'`. This adapter restores server registrations and
stores authentication separately. The latest authentication record overrides
the combined catalogue snapshot; `null` is a cleared-session record. Writes
must complete durably before returning. A failed write must throw or return
`false` from `writeAuthentication`. Read-back must return the committed value.
The host owns encryption, access control, and exclusive process access. Do not
let two processes renew the same saved session without shared coordination.

The SDK saves a refresh request ID before sending a renewal. On restart it
reuses that ID, then saves and verifies the replacement credentials before
returning the new access token. Renewal requests omit cookies and reject
redirects. Keep all authentication fields, including the OAuth client ID and
refresh request ID, in the durable record.

`@chatto/client/auth/oauth` provides `createOAuthFlow`, `isOAuthCallback`, and
`exchangeOAuthCode` for native hosts. Supply discovery's authorization URL, the
host's public OAuth client ID, and a literal loopback HTTP callback URL
or the built-in `chatto://desktop/servers/callback?mode=popup` callback. The
host opens the returned authorization URL in the system browser and receives
the callback. The helpers use S256 PKCE, transaction state, exact callback
validation, a required issuer check, and a bounded token exchange. Keep the
flow and callback in memory. Never log their code or verifier. The host owns
the loopback listener, cancellation, consent UI, and client metadata document.

### Sign in from a web app

Follow the [web app quickstart](https://dev-docs.chatto.run/guides/integrations/web-app/) or see [Room Finder](https://github.com/chattocorp/chatto/blob/main/examples/web-app/README.md) for a complete TypeScript app with a live room directory.

Use `createBrowserAuth` for a **remote** Chatto server. Serve an OAuth client
metadata document at the HTTPS `clientId` URL. List the exact callback URL in
`redirect_uris`. Chatto fetches the metadata from your host. The user's browser
contacts the Chatto server for discovery and sign-in and the selected identity
provider for authentication. Each service the browser contacts receives the
user's IP address.

On the dedicated callback route, run this code **before creating a client**.
The same route starts the popup and delivers its result. Do not mount the main
app or start another session in that window.

```ts
import { completeBrowserAuthCallback } from '@chatto/client/auth/browserCallback';

try {
  const result = await completeBrowserAuthCallback();
  if (result === 'complete') document.body.textContent = 'You can close this window.';
} catch {
  document.body.textContent = 'Sign-in failed. Close this window and try again.';
}
```

In the main app, call `signIn` or `signUp` directly from a click handler.
The popup must open before any asynchronous work. The server decides which
providers, signup methods and consent screens apply.

```ts
import { createClient } from '@chatto/client';
import { createBrowserAuth, OAuthPopupError } from '@chatto/client/auth/browser';

const client = createClient({ storage: 'device' });
const auth = createBrowserAuth(client, {
  serverUrl: 'https://chat.example',
  clientId: 'https://app.example/client.json',
  redirectUri: 'https://app.example/callback'
});
client.start();

auth.subscribe(({ status, user }) => {
  document.querySelector('#status')!.textContent = user?.displayName ?? status;
});

async function enter(signup: boolean) {
  try {
    const server = await (signup ? auth.signUp() : auth.signIn());
    await server.ready();
  } catch (error) {
    let message = 'Could not sign in.';
    if (error instanceof OAuthPopupError) {
      if (error.reason === 'cancelled') return;
      if (error.reason === 'blocked') message = 'Allow popups and try again.';
      if (error.code === 'access-denied') message = 'Access was denied.';
    }
    document.querySelector('#status')!.textContent = message;
  }
}

document.querySelector('#login')!.addEventListener('click', () => void enter(false));
document.querySelector('#signup')!.addEventListener('click', () => void enter(true));
```

For `reason === 'failed'`, use the optional `OAuthPopupError.code` to choose
a message. Keep a fallback for new or absent codes. Callback error text is
untrusted and omitted from the exception. If Chatto cannot verify your
metadata or callback URL, it can only show the error in the popup. The
opener may report a timeout or cancellation.

- Creation starts discovery and restores only this registration. A saved session
  needs the same server origin and client ID. With an explicit `serverId`,
  a missing or different session client ID requires a new sign-in. The
  controller cannot display or revoke that session.
- Sign-in checks live discovery before navigating. Desktop hosts can supply
  `onWindowClosed` to report popup closure. Use `allowInsecureServer: true`
  only for development on trusted networks. HTTP exposes credentials.
- The default storage is memory.
  Device storage keeps credentials in local storage, readable by scripts on
  your origin. Use one device-storage client per page and one app per origin.
- `await auth.ready()` waits for a saved viewer or returns immediately when
  signed out. A temporary failure rejects the wait. The client keeps retrying.
  `auth.server` and `auth.user` are available after viewer verification.
  Read them again after session changes because the registry replaces the store.
- `(await auth.discover()).authProviders` lists provider IDs and labels. Pass
  `{ providerId }` to either method to start a provider directly.
- A new attempt replaces the pending attempt. `auth.cancel()` cancels pending
  sign-in. A failed attempt leaves an existing session intact. `signingIn` and
  `signingOut` track progress separately from the verified session.
  Sign out before switching accounts to revoke the previous session.
- `await auth.signOut()` clears credentials and keeps the registration.
  The result has `revoked: true` only when Chatto confirms logout. A network
  failure clears local credentials and returns `revoked: false`. An HTTP
  rejection or a failed all-sessions request keeps the session and throws.
  The provider login is separate.
  Offer `{ allSessions: true }` only with `discoverFeatures: true` and after
  `server.serverInfo.supportsAllSessionsSignOut` becomes true.
- `auth.dispose()` stops subscriptions and pending sign-in. It leaves the
  session and client intact. Pair `client.start()` with `client.stop()` and
  call `client.close()` when the host no longer needs the client.

### Browser OAuth popups

A web app supplies its public client metadata, a same-origin launch page and
a registered callback page. The client exposes the following low-level helpers.

1. In the click handler, use `randomOAuthValue` from `@chatto/client/auth/oauth`
   to create a verifier (64 bytes) and state (32 bytes). Keep both in memory.
   Call `openOAuthPopup(state, { launchUrl })` from
   `@chatto/client/auth/oauthPopup` before the first `await`.
2. Build the URL with `authorizationRequestUrl` from the OAuth module. Pass
   the server origin, its discovered authorization endpoint, your client ID,
   redirect URI, verifier and state. Call `await popup.navigate(url)`.
3. On the launch page, poll `readAuthorizationLaunchTarget(location.hash.slice(1))`
   from `@chatto/client/auth/authorizationWindow` only while the page is visible.
   Use `location.replace(target)` when the target is available. Bound the wait
   and show an error for an expired or invalid record.
4. On the callback page, parse the URL with `oauthPopupResponseFromURL` and
   send the result with `deliverOAuthPopupResponse` from the popup module.
   Allow time for delivery before closing the window.
5. In the opening window, call `requireAuthorizationCode(await popup.response, origin)`
   from the popup module. It checks the response issuer before you pass the
   code to `exchangeAuthorizationCode`. Use the same origin, client ID,
   redirect URI and verifier as in step 2. Call `popup.cancel()` if preparation
   fails or the user cancels. Never log the callback or credentials.

Pass returned credentials through `persistedBearerSession`, combine them with
`emptyServerSession()`, and supply the session to `registry.addServer`.
The SDK then owns renewal and realtime state.

### Native password sign-in

`passwordLogin(origin, { login, password }, { signal })` returns renewable human
credentials on servers that permit direct password login. Native hosts supply
their own secure password field. The request has a 15-second timeout and a
64 KiB response limit. It omits cookies, rejects redirects, and accepts HTTPS
or loopback HTTP origins without paths, queries, or fragments.

Pass the credentials through `persistedBearerSession` from
`@chatto/client/auth/bearerSession`, combine them with `emptyServerSession()`
from `@chatto/client/server/sessions`, and supply that session to
`client.registry.addServer(registration, session)`. The SDK then owns token
renewal and realtime state. This function does not save passwords or sessions.
Errors expose a status and a fixed message, never the server response body.
Remote `signOutServer` requests also omit cookies and reject redirects.

### Read state

Use `server.readState.markRoomAsRead(roomId, { upToEventId, signal })` for the
room timeline and `markThreadAsRead(roomId, threadRootEventId, options)` for a
thread. Omit the options to read through the latest message.
For an explicit action, use `markRoomAndThreadsAsRead(roomId)` or
`markServerAsRead()`. Servers without `markThreadsRead` can advance only the
room marker for a room action. If your host enables feature discovery, check
`server.serverInfo.supportsMarkServerRead` before you use the server action.
Otherwise, check for `markServerRead` in the server feature catalog.
The action sends one request and returns `Promise<void>`. Older servers
reject the request. A change with `scope: 'server'` applies to all rooms,
direct messages and threads, including messages that become visible later.

The client refreshes loaded views after a successful read. Hosts with a
separate cache can subscribe to `server.onReadStateChanged(listener)`.
A local read and its realtime event can both report the same change.

### State of the host

The client keeps server data. A host keeps its own state, such as sidebar
grouping, search results, call media, or a query cache, next to each server:

- Derive state from the server where possible. Derived state follows the
  server and needs no cleanup.
- A host that copies server data must clear the copy at the server's
  boundary events: `onReset`, `onRoomAccessLost`, `onRoomAccessRestored`,
  `onUserDeleted`, `onAuthorityChanged`, `onPermissionsChanged`,
  `onSessionEnded`, and `onDispose`. `onUpdate` reports every applied event
  and resource. The server emits each event synchronously, after it removed
  its own copies.
- A listener that throws at a privacy boundary fails the private-data
  cleanup: the server then does not report its projection as current. The
  server waits for a promise that an `onPermissionsChanged` listener returns.
- `registry.watchStores(setup)` calls `setup` for each server when the
  registry creates it, before the server receives realtime data.

### Svelte

Import `@chatto/client/svelte` once, before a component reads a server.
Svelte then tracks reads in components, `$derived`, and `$effect`:

```svelte
<script lang="ts">
  import '@chatto/client/svelte';
  import { client } from '$lib/client';

  let { serverId } = $props();
  const server = $derived(client.server(serverId));
</script>

{#each server?.roomList.rooms ?? [] as room (room.id)}
  <p>{room.name}</p>
{/each}
```

Other frameworks can use `setReadHook` and `subscribe` from
`@chatto/client/reactivity` in the same way.

### Voice calls

A server tracks its active calls in `projection.activeCalls`. The client
contains no media implementation. A host that joins calls implements the
media, reads call permissions from the projected rooms, and leaves a call at
`onRoomAccessLost` and `onDispose`.

## Reactivity

The package has a small signal library in `@chatto/client/reactivity`:
`signal`, `computed`, `effect`, `effectRoot`, `batch`, `untrack`,
`subscribe`, `ReactiveMap`, and `ReactiveSet`. Computed values are lazy.
Effects run synchronously when the outermost write ends.

## Development

```sh
mise test-chatto-client   # type checks, lint, and tests
```

`src/types.ts` and `src/types/admin.ts` are generated from
`@chatto/api-types`; `mise codegen-proto` updates them, and the package
check fails when they are out of date.

See [MAINTAINING.md](https://github.com/chattocorp/chatto/blob/main/packages/chatto-client/MAINTAINING.md)
for package checks and release instructions.

The client and bundled generated protocol code use Apache-2.0;
the npm package includes its license and a `NOTICE` file.
