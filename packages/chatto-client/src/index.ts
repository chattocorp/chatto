/**
 * The Chatto client.
 *
 * - {@link createClient} creates an isolated client. `client.connect()`
 *   adds a server with an API key; the server's `run()` handles the messages
 *   addressed to it. `client.server(id)` returns a server that the client
 *   has, the same type.
 * - {@link createOnDemandClient} loads optional server resources on demand.
 * - {@link createApi} makes stateless requests, for example in a webhook
 *   handler.
 * - `@chatto/client/types` re-exports the protocol messages and services.
 *
 * Applications with a UI use the stores of a client, and the adapter in
 * `@chatto/client/svelte`.
 */

export { createClient, createOnDemandClient, ChattoClient, type ClientOptions } from './client.js';
export {
  Server,
  type ConnectOptions,
  type ConsumeEventsOptions,
  type MessageContext,
  type InteractionContext,
  type RunHandlers,
  type RunOptions,
  type ServerStatus,
  type SnapshotInfo
} from './server/server.js';
export type { AuthorityChange, ProjectionReset, RoomAccessLoss } from './server/storeEvents.js';
export { Api, createApi, type ApiOptions } from './api.js';
export {
  conversationKey,
  MessagingRequests,
  ADDRESSING_REASONS,
  DEFAULT_ADDRESSING_REASONS,
  replyDestination,
  type AddressedMessage,
  type AddressingOptions,
  type AddressingReason,
  type AssetAccess,
  type ServiceSource
} from './messaging/requests.js';
export type {
  AttachmentContent,
  AttachmentReadOptions,
  ChattoMessage,
  Destination,
  MessageAttachmentInfo,
  RealtimeStatus,
  RequestOptions,
  ThreadLocation,
  ThreadMessage,
  ThreadRead,
  ThreadReadOptions
} from './messaging/types.js';
export { withTyping, startTyping, type TypingUpdate } from './messaging/typing.js';
export { createDeliveryTracker, type DeliveryTracker } from './messaging/deliveries.js';
export {
  MessageSendExpiredError,
  MESSAGE_SEND_RETRY_WINDOW_MS,
  type MessageSendOperation
} from './messaging/messageSend.js';
export type { LiveServers } from './server/realtimeTransport.js';
export type { KeepRecent } from './server/roomStores.js';
export { setDebugLogging } from './util/debugLog.js';
export { RealtimeEvent } from '@chatto/api-types/realtime/v1/realtime_pb';
export { RoomKind } from '@chatto/api-types/api/v1/rooms_pb';

export { passwordLogin, PasswordLoginError } from './auth/passwordLogin.js';

export type { ServerRegistryPersistence, ServerAuthentication } from './server/registry.js';
export type { ReadStateChange, ReadStateStore } from './server/readState.js';

export * from './genui.js';
export {
  MessageUIHandle,
  type GenUIView,
  type GenUIInteraction,
  type MessageUITarget,
  type MessageUIPublicationStatus,
  type MessageUIState,
  type MessageUIViewChange,
  type MessageUIUpdateOptions,
  type UIMessageOptions,
  type CreateMessageResult,
  type PostMessageResult
} from './messaging/messageUI.js';
export type { LiveMessageUIHandle } from './server/messageUIViews.js';
