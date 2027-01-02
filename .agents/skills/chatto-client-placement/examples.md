# Client and frontend examples

## Placement Table

| Concern                        | `@chatto/client`                                                         | Frontend                                                          |
| ------------------------------ | ------------------------------------------------------------------------ | ----------------------------------------------------------------- |
| A new RPC                      | Facade in `src/api/`                                                     | Only the [allowed modules](SKILL.md#allowed-frontend-api-modules) |
| Server and room data           | Stores in `src/server/` and `src/room/`                                  | Derive from the store in components                               |
| A copy of server data          | Emit a boundary event (`src/server/storeEvents.ts`) for new boundaries   | Keep the copy and clear it at the boundary events                 |
| Per-server UI state            | None                                                                     | `serverUi(store)` in `$lib/state/servers/serverUi.ts`              |
| Snapshot query caches          | None                                                                     | `$lib/query`; `cacheRegistry.ts` connects them to boundary events |
| Errors                         | Keep the error object                                                    | `errorMessage()` or `toastError()` from `$lib/utils/errorMessage` |
| Render data from client stores | `src/timeline/`                                                          | Other render data in `$lib/render`                                |
| Text in client data            | Take labels from the host (`DirectMessageLabels` in `timeline/users.ts`) | Supply translated labels (`$lib/render/directMessageLabels.ts`)   |
| Server catalogue policy        | Registry API only (ADR-112)                                              | `$lib/serverCatalogue`                                            |

## Features With Parts In Both

Most features have three parts:

1. A facade in the client's `src/api/`.
2. State in a client server or room store, when hosts read the data.
3. Frontend UI state in `serverUi`. It derives from the store. When it keeps
   a copy of server data, it clears the copy at the store's boundary events:
   `onReset`, `onRoomAccessLost`, `onRoomAccessRestored`, `onUserDeleted`,
   `onAuthorityChanged`, `onPermissionsChanged`, `onSessionEnded`, and
   `onDispose`.

Use these features as examples:

- **Message search.** Facade: `packages/chatto-client/src/api/messageSearch.ts`.
  The client keeps no search state. The frontend keeps the search sessions in
  `$lib/state/servers/messageSearch.ts`. `serverUi.ts` clears them at
  `onReset`, `onRoomAccessLost`, `onUserDeleted`, and `onPermissionsChanged`.
- **Voice calls.** Facade: `src/api/voiceCalls.ts`. Store state:
  `projection.activeCalls`. The frontend keeps the LiveKit media, sounds, and
  toasts in `$lib/state/servers/voiceCall.svelte.ts`.
- **Notifications.** Facade: `src/api/notifications.ts`. Store:
  `src/server/notifications.ts`, with `notificationTarget`. The frontend
  keeps attention and read views (`notificationAttention.ts`, `readViews.ts`)
  and turns targets into routes (`$lib/notificationPath.ts`).

## Protocol Facts With Display Parts

Some features have a protocol part in the client and a display part in the
frontend. Use them as patterns:

- Message timestamp tokens: the client's `messaging/timestampTokens.ts` has
  the `<t:EPOCH:F>` format. `$lib/messageTimestamps.ts` renders tokens.
- Custom status templates: the client's `util/customStatusTemplates.ts` has
  the `chatto:status:<id>` tokens. `$lib/customStatusTemplates.ts` adds the
  translated labels.
- Permissions: the client's `util/permissionCatalog.ts` mirrors
  `cli/internal/core/permission.go`. `$lib/permissions.ts` adds the
  translated descriptions and help.
- Presence: the client's `server/presenceTracking.ts` loads the choice and
  sends heartbeats. `$lib/state/servers/presenceTracking.ts` connects one
  tracker to the chat root.

## Frontend Modules That Look Like Client Code

These modules stay in the frontend. Do not move them without a new reason:

- `$lib/mentions.ts`: mention detection uses the frontend's Markdown
  renderer. The server resolves mentions and tells bots why a message
  addresses them.
- `$lib/state/servers/roomUnread.ts` and `roomDirectory.ts`: optimistic
  read-state and membership changes, so the UI responds before the server
  confirms. Store events confirm them. Each host decides about its own
  optimistic UI.

## Common Mistakes

- A request helper in `$lib` because "only the frontend uses it".
- A client store that imports host state or calls back into the UI.
- Display text, translated text, or toasts in the client.
- A frontend copy of server data that does not clear at boundary events.
- Svelte runes, `svelte/reactivity`, or `$lib` imports in the client outside
  `src/svelte/`.
