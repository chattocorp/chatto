/**
 * Request helpers for messages, threads, reactions, typing, and addressing.
 *
 * A {@link Connection} and a stateless `Api` both expose these helpers. They
 * need no realtime connection. Each request has a ten-second timeout and is
 * not automatically retried: a failed write can still have reached the server.
 * Retain a `prepareMessage` operation for explicit retries of one message.
 */

import {
  encodeDocument,
  publication,
  MessageUIHandle,
  type MessageUITarget,
  type UIMessageOptions,
  type CreateMessageResult,
  type PostMessageResult
} from './messageUI.js';
import type { ServiceType } from '@bufbuild/protobuf';
import type { Client } from '@connectrpc/connect';
import { MessageService } from '@chatto/api-types/api/v1/messages_connect';
import { RoomService } from '@chatto/api-types/api/v1/rooms_connect';
import { ThreadService } from '@chatto/api-types/api/v1/threads_connect';
import { AssetService } from '@chatto/api-types/api/v1/attachments_connect';
import { ImageFitMode, ImageTransformOptions } from '@chatto/api-types/api/v1/common_pb';
import type { MessageAttachment } from '@chatto/api-types/api/v1/message_types_pb';
import type { RoomTimelinePage } from '@chatto/api-types/api/v1/room_timeline_pb';
import { RoomKind } from '@chatto/api-types/api/v1/rooms_pb';
import type { RealtimeEvent } from '@chatto/api-types/realtime/v1/realtime_pb';
import { withTyping } from './typing.js';
import { createMessageSend, type MessageSendOperation } from './messageSend.js';
import { StaleResponseError } from '../api/connect.js';
import type {
  AttachmentContent,
  AttachmentReadOptions,
  ChattoMessage,
  Destination,
  MessageAttachmentInfo,
  RequestOptions,
  ThreadLocation,
  ThreadMessage,
  ThreadRead,
  ThreadReadOptions
} from './types.js';

/** Timeout of one request. */
const REQUEST_TIMEOUT_MS = 10_000;
/** Total timeout of a complete thread read. */
const THREAD_READ_TIMEOUT_MS = 30_000;
/** Largest message body in Unicode code points. */
const MESSAGE_CHUNK_LENGTH = 8000;
/** Thread events requested per page. */
const THREAD_PAGE_SIZE = 100;
/** Default size limit of attachment content. */
const DEFAULT_ATTACHMENT_BYTES = 5 * 1024 * 1024;
/** Timeout of one attachment download. */
const ATTACHMENT_TIMEOUT_MS = 30_000;

/**
 * Why a message is addressed to the viewer; see `addressedMessage`.
 *
 * - `direct_message`: a message in a direct message room.
 * - `mention`: a mention of the viewer by name.
 * - `role_mention`: a mention of a role that the viewer has.
 * - `here_mention`: an `@here` mention while the viewer was not offline.
 * - `all_mention`: an `@all` mention.
 * - `reply`: a reply to one of the viewer's messages.
 */
export type AddressingReason = (typeof ADDRESSING_REASONS)[number];

/** Every {@link AddressingReason}. */
export const ADDRESSING_REASONS = Object.freeze([
  'direct_message',
  'mention',
  'role_mention',
  'here_mention',
  'all_mention',
  'reply'
] as const);

/** The reasons that `addressedMessage` recognizes by default. */
export const DEFAULT_ADDRESSING_REASONS: readonly AddressingReason[] = Object.freeze([
  'direct_message',
  'mention',
  'reply'
] as const);

/** The reason for each kind of mention that includes the viewer. */
const MENTION_REASONS = {
  direct: 'mention',
  role: 'role_mention',
  here: 'here_mention',
  all: 'all_mention'
} as const satisfies Record<string, AddressingReason>;

/** Options for `addressedMessage`. */
export interface AddressingOptions extends RequestOptions {
  /**
   * The reasons to recognize. Default: {@link DEFAULT_ADDRESSING_REASONS},
   * so role, `@here`, and `@all` mentions do not address the viewer.
   */
  reasons?: readonly AddressingReason[];
}

/** A textual message addressed to the viewer, the account of the API key. */
export interface AddressedMessage extends ChattoMessage {
  body: string;
  /** When the message was posted, as an ISO 8601 timestamp. */
  occurredAt?: string;
  reasons: AddressingReason[];
}

/**
 * How a client fetches attachment content: the server origin and a fetch
 * function. Attachment addresses carry their own access tickets, so the fetch
 * sends no credentials. Every download goes to `origin`.
 */
export interface AssetAccess {
  origin: string;
  fetch: typeof globalThis.fetch;
}

/** Anything that creates typed service clients, such as a connection or an `Api`. */
export interface ServiceSource {
  service<T extends ServiceType>(service: T): Client<T>;
}

/** Reply in the original thread and reference the message that prompted the reply. */
export function replyDestination(
  message: Pick<ChattoMessage, 'id' | 'roomId' | 'threadRootId'>
): Destination {
  return {
    roomId: message.roomId,
    threadRootId: message.threadRootId ?? message.id,
    inReplyTo: message.id
  };
}

/**
 * The default conversation scope: viewer, room, thread, and sender. Keep keys
 * of different servers apart. Hosts can use their own key when participants
 * should share a conversation.
 */
export function conversationKey(
  viewerId: string,
  message: Pick<ChattoMessage, 'id' | 'roomId' | 'threadRootId' | 'authorId'>
): string {
  return JSON.stringify([
    viewerId,
    message.roomId,
    message.threadRootId ?? message.id,
    message.authorId
  ]);
}

/**
 * Call options for one request: the caller's cancellation and the request
 * timeout. A cancelled caller sends nothing.
 */
function callOptions(signal: AbortSignal | undefined, timeoutMs = REQUEST_TIMEOUT_MS) {
  signal?.throwIfAborted();
  return { signal, timeoutMs };
}

/** Request helpers bound to one server and one viewer. */
export class MessagingRequests {
  readonly #assetService: Client<typeof AssetService>;
  readonly #assets?: AssetAccess;
  readonly #messages: Client<typeof MessageService>;
  readonly #rooms: Client<typeof RoomService>;
  readonly #threads: Client<typeof ThreadService>;
  readonly #viewerId: (options: RequestOptions) => Promise<string>;
  readonly #dataGeneration?: () => number;

  /**
   * `viewerId` returns the account of the source's token. Thread reads and
   * addressing use it. `assets` lets `readAttachment` fetch attachment content.
   * `dataGeneration` binds prepared sends to the current account and privacy scope.
   */
  constructor(
    source: ServiceSource,
    viewerId: (options: RequestOptions) => Promise<string>,
    assets?: AssetAccess,
    dataGeneration?: () => number
  ) {
    this.#assetService = source.service(AssetService);
    this.#assets = assets;
    this.#messages = source.service(MessageService);
    this.#rooms = source.service(RoomService);
    this.#threads = source.service(ThreadService);
    this.#viewerId = viewerId;
    this.#dataGeneration = dataGeneration;
  }

  /** Stateless publication and submission helpers for a single message. */
  messageUI(target: MessageUITarget) {
    return new MessageUIHandle(this.#messages, target, this.#dataGeneration);
  }

  /**
   * Read one visible message. Returns undefined when it is missing or does
   * not match the room. Request failures reject.
   */
  async getMessage(
    { roomId, messageId }: { roomId: string; messageId: string },
    { signal }: RequestOptions = {}
  ): Promise<ChattoMessage | undefined> {
    const { message } = await this.#messages.getMessage(
      { roomId, eventId: messageId },
      callOptions(signal)
    );
    if (!message || message.id !== messageId || message.roomId !== roomId || !message.actorId)
      return;
    return {
      id: message.id,
      roomId: message.roomId,
      authorId: message.actorId,
      ...(message.hasUi ? { hasUi: true } : {}),
      ...(message.echoOfEventId ? { echoOfEventId: message.echoOfEventId } : {}),
      ...(message.threadRootEventId ? { threadRootId: message.threadRootEventId } : {}),
      ...(message.inReplyTo ? { inReplyTo: message.inReplyTo } : {}),
      ...(message.attachments.length
        ? { attachments: message.attachments.map(attachmentInfo) }
        : {}),
      // A message without text has an empty body; report it as absent.
      ...(message.body ? { body: message.body } : {})
    };
  }

  /**
   * Send one message. An explicit `inReplyTo` takes precedence over the
   * destination's. Returns the ID of the new message. Rejects when the
   * response has no message ID, although the server can have created it.
   */
  async createMessage(
    destination: Destination,
    body: string,
    { signal, ...options }: UIMessageOptions & { inReplyTo?: string; idempotencyKey?: string } = {}
  ): Promise<CreateMessageResult> {
    return this.prepareMessage(destination, body, options).send({ signal });
  }

  /** Prepare one message for retries with a stable UUID and exact arguments. */
  prepareMessage(
    destination: Destination,
    body: string,
    {
      inReplyTo,
      idempotencyKey,
      ui
    }: Pick<UIMessageOptions, 'ui'> & { inReplyTo?: string; idempotencyKey?: string } = {}
  ): MessageSendOperation<CreateMessageResult> {
    if (ui !== undefined && Array.from(body).length > MESSAGE_CHUNK_LENGTH)
      throw new RangeError('GenUI needs one message of at most 8000 characters');
    const generation = this.#dataGeneration?.();
    const request = {
      ...(ui === undefined ? {} : { ui: encodeDocument(ui) }),
      roomId: destination.roomId,
      body,
      threadRootEventId: destination.threadRootId,
      inReplyTo: inReplyTo ?? destination.inReplyTo ?? ''
    };
    return createMessageSend({
      idempotencyKey,
      assertScope: () => {
        if (generation !== this.#dataGeneration?.()) throw new StaleResponseError(false);
      },
      prepare: async (key) => ({ ...request, idempotencyKey: key }),
      post: async (request, { signal }) => {
        const response = await this.#messages.createMessage(request, callOptions(signal));
        const id = response.message?.id;
        if (!id) throw new Error('Chatto did not return the ID of the new message');
        return ui === undefined ? { id } : { id, publication: publication(response.uiPublication) };
      }
    });
  }

  /**
   * With UI, require one message and return publication status.
   * Otherwise send text of any length: it is split at 8000 Unicode code points and the
   * parts are sent in order. A failed part stops delivery; earlier parts can
   * already have been delivered. Returns the IDs of the new messages, in order.
   */
  async postMessage(
    destination: Destination,
    body: string,
    options: UIMessageOptions = {}
  ): Promise<PostMessageResult> {
    if (options.ui !== undefined) {
      const { id, publication } = await this.createMessage(destination, body, options);
      return { ids: [id], publication };
    }
    const characters = Array.from(body);
    const ids: string[] = [];
    for (let offset = 0; offset < Math.max(1, characters.length); offset += MESSAGE_CHUNK_LENGTH) {
      const { id } = await this.createMessage(
        destination,
        characters.slice(offset, offset + MESSAGE_CHUNK_LENGTH).join(''),
        options
      );
      ids.push(id);
    }
    return { ids };
  }

  /** Post in the message's thread with a reference to the message; see {@link postMessage}. */
  reply(
    message: ChattoMessage,
    body: string,
    options: UIMessageOptions = {}
  ): Promise<PostMessageResult> {
    return this.postMessage(replyDestination(message), body, options);
  }

  /** Refresh the thread's typing indicator once. */
  async refreshTyping(destination: Destination, { signal }: RequestOptions = {}): Promise<void> {
    await this.#rooms.refreshTypingIndicator(
      { roomId: destination.roomId, threadRootEventId: destination.threadRootId },
      callOptions(signal)
    );
  }

  /**
   * Show the typing indicator in the destination's thread while `work` runs.
   * Typing failures are ignored; the result or error is the work's.
   */
  withTyping<Result>(
    destination: Destination,
    work: () => Promise<Result>,
    { signal = new AbortController().signal }: RequestOptions = {}
  ): Promise<Result> {
    return withTyping(
      signal,
      (refreshSignal) => this.refreshTyping(destination, { signal: refreshSignal }),
      work
    );
  }

  /** Add a reaction to a message, which can differ from the thread root. */
  async addReaction(
    { roomId, messageId }: { roomId: string; messageId: string },
    emoji: string,
    { signal }: RequestOptions = {}
  ): Promise<void> {
    await this.#messages.addReaction(
      { roomId, messageEventId: messageId, emoji },
      callOptions(signal)
    );
  }

  /**
   * Read a thread within 30 seconds. Without `after`, returns the root and the
   * newest `limit` replies (100 by default); `olderOmitted` tells whether older
   * replies exist. With `after`, a `cursor` from an earlier read, returns only
   * newer messages and reads as many pages as needed. Rejects an empty `after`
   * cursor (omit `after` to read from the start), missing pages, and
   * pagination that does not advance.
   */
  async readThread(
    location: ThreadLocation,
    { signal, after, limit = THREAD_PAGE_SIZE }: ThreadReadOptions = {}
  ): Promise<ThreadRead> {
    if (after === '') throw new Error('A thread cursor must not be empty');
    const readSignal = AbortSignal.any([
      ...(signal ? [signal] : []),
      AbortSignal.timeout(THREAD_READ_TIMEOUT_MS)
    ]);
    const viewerId = await this.#viewerId({ signal: readSignal });
    const rootId = location.threadRootId;
    const readPage = async (cursor?: string) => {
      const { page } = await this.#threads.getThreadEvents(
        {
          roomId: location.roomId,
          threadRootEventId: rootId,
          limit,
          cursor: cursor ? { case: 'after', value: cursor } : { case: undefined }
        },
        callOptions(readSignal)
      );
      if (!page) throw new Error('Chatto did not return the thread page');
      return page;
    };
    const pages: RoomTimelinePage[] = [];
    let cursor = after;
    let olderOmitted = false;
    if (after === undefined) {
      const page = await readPage();
      pages.push(page);
      cursor = page.endCursor || undefined;
      olderOmitted = page.hasOlder;
    } else {
      const seen = new Set<string>();
      while (true) {
        if (seen.has(cursor!)) throw new Error('Thread pagination did not advance');
        seen.add(cursor!);
        const page = await readPage(cursor);
        pages.push(page);
        if (!page.hasNewer) {
          cursor = page.endCursor || cursor;
          break;
        }
        if (!page.endCursor) throw new Error('Thread pagination did not advance');
        cursor = page.endCursor;
      }
    }

    const users = Object.assign({}, ...pages.map((page) => page.includes?.users ?? {})) as Record<
      string,
      { login: string; displayName: string }
    >;
    const events = pages.flatMap((page) => page.events);
    const root = events.find((event) => event.id === rootId);
    const seen = new Set<string>();
    const messages = [
      ...(root ? [root] : []),
      ...events.filter((event) => event.id !== rootId)
    ].flatMap((event): ThreadMessage[] => {
      if (!event.id || seen.has(event.id) || event.event.case !== 'messagePosted') return [];
      seen.add(event.id);
      const message = event.event.value.message;
      if (
        !message ||
        message.deletedAt ||
        (!message.body && !message.attachments.length && !message.hasUi)
      )
        return [];
      const attachments = message.attachments.map(attachmentInfo);
      const user = message.actorId ? users[message.actorId] : undefined;
      const name = user?.displayName || user?.login;
      return [
        {
          id: event.id,
          authorId: message.actorId || undefined,
          ...(name ? { authorName: name } : {}),
          ...(user?.login ? { authorLogin: user.login } : {}),
          body: message.body ?? '',
          ...(message.hasUi ? { hasUi: true } : {}),
          ...(attachments.length ? { attachments } : {}),
          fromViewer: message.actorId === viewerId
        }
      ];
    });
    return { messages, ...(cursor ? { cursor } : {}), olderOmitted };
  }

  /**
   * Read the content of one attachment in a room that the viewer can read. An
   * image with `maxImageSize` is resized on the server. The request fails when
   * the content is larger than `maxBytes` (default 5 MB), when the server
   * returns no address for it, or when this client cannot fetch assets. The
   * download has a 30-second timeout and does not follow redirects.
   */
  async readAttachment(
    { roomId, attachmentId }: { roomId: string; attachmentId: string },
    { signal, maxImageSize, maxBytes = DEFAULT_ATTACHMENT_BYTES }: AttachmentReadOptions = {}
  ): Promise<AttachmentContent> {
    if (!this.#assets) throw new Error('This client cannot read attachment content');
    const size = maxImageSize && Math.max(1, Math.min(2048, Math.round(maxImageSize)));
    const { assets } = await this.#assetService.batchGetAssets(
      {
        roomId,
        assetIds: [attachmentId],
        ...(size
          ? {
              thumbnail: new ImageTransformOptions({
                width: size,
                height: size,
                fit: ImageFitMode.CONTAIN
              })
            }
          : {})
      },
      callOptions(signal)
    );
    const asset = assets.find((entry) => entry.id === attachmentId);
    if (!asset) throw new Error('Attachment not found');
    const resized = Boolean(size && asset.contentType.startsWith('image/'));
    if (!resized && Number(asset.size) > maxBytes) throw new Error('Attachment is too large');
    const path = resized ? asset.thumbnailAssetUrl?.url : asset.assetUrl?.url;
    if (!path) throw new Error('Chatto did not return an address for the attachment');
    // The server can return an absolute address on its public URL, which a host on an internal
    // address cannot reach. Asset tickets sign the path, so the client requests it from its own
    // origin and never sends a request to another host.
    const returned = new URL(path, this.#assets.origin);
    if (!returned.pathname.startsWith('/assets/'))
      throw new Error('Chatto returned an unexpected attachment address');
    const url = new URL(returned.pathname + returned.search, this.#assets.origin);
    // `download=1` streams the original from Chatto instead of redirecting to object storage.
    if (!resized) url.searchParams.set('download', '1');
    const response = await this.#assets.fetch(url, {
      signal: AbortSignal.any([
        ...(signal ? [signal] : []),
        AbortSignal.timeout(ATTACHMENT_TIMEOUT_MS)
      ]),
      redirect: 'error'
    });
    if (!response.ok) {
      await response.body?.cancel().catch(() => {});
      throw new Error(`Attachment request failed (HTTP ${response.status})`);
    }
    return {
      filename: asset.filename,
      contentType: response.headers.get('content-type')?.split(';')[0]?.trim() || asset.contentType,
      data: await readLimited(response, maxBytes)
    };
  }

  /**
   * Recognize a realtime event as a message addressed to the viewer for one of
   * the enabled reasons (see {@link AddressingReason}): a textual direct
   * message, a mention that includes the viewer, or a reply to one of the
   * viewer's messages. Only an unmentioned reply needs a lookup, which
   * verifies the author, room, and thread. The viewer's own messages,
   * other events, and messages without text return undefined. Lookup errors
   * and cancellation reject.
   */
  async addressedMessage(
    event: RealtimeEvent,
    { signal, reasons: enabled = DEFAULT_ADDRESSING_REASONS }: AddressingOptions = {}
  ): Promise<AddressedMessage | undefined> {
    signal?.throwIfAborted();
    if (event.event.case !== 'messagePosted' || !event.id || !event.actorId) return;
    const viewerId = await this.#viewerId({ signal });
    if (event.actorId === viewerId) return;
    const message = event.event.value;
    if (message.bodyPlaintext === undefined || !message.roomId) return;
    const reasons: AddressingReason[] = [];
    if (enabled.includes('direct_message') && message.roomKind === RoomKind.DM)
      reasons.push('direct_message');
    for (const mention of message.mentions) {
      if (!mention.includesViewer || !mention.cause.case) continue;
      const reason = MENTION_REASONS[mention.cause.case];
      if (enabled.includes(reason) && !reasons.includes(reason)) reasons.push(reason);
    }
    if (enabled.includes('reply') && !reasons.length && message.inReplyTo) {
      const target = await this.getMessage(
        { roomId: message.roomId, messageId: message.inReplyTo },
        { signal }
      );
      signal?.throwIfAborted();
      if (
        target?.authorId === viewerId &&
        (target.threadRootId || target.id) === (message.threadRootEventId || message.inReplyTo)
      )
        reasons.push('reply');
    }
    if (!reasons.length) return;
    return {
      id: event.id,
      roomId: message.roomId,
      authorId: event.actorId,
      body: message.bodyPlaintext,
      ...(message.hasUi ? { hasUi: true } : {}),
      ...(message.echoOfEventId ? { echoOfEventId: message.echoOfEventId } : {}),
      ...(message.threadRootEventId ? { threadRootId: message.threadRootEventId } : {}),
      ...(message.inReplyTo ? { inReplyTo: message.inReplyTo } : {}),
      ...(event.createdAt ? { occurredAt: event.createdAt.toDate().toISOString() } : {}),
      reasons
    };
  }
}

/** Attachment metadata for hosts, without asset addresses. */
function attachmentInfo(attachment: MessageAttachment): MessageAttachmentInfo {
  return {
    id: attachment.id,
    filename: attachment.filename,
    contentType: attachment.contentType,
    ...(attachment.width ? { width: attachment.width } : {}),
    ...(attachment.height ? { height: attachment.height } : {}),
    ...(attachment.description ? { description: attachment.description } : {})
  };
}

/** Read a response body, and stop with an error when it exceeds `maxBytes`. */
async function readLimited(response: Response, maxBytes: number): Promise<Uint8Array> {
  const declared = Number(response.headers.get('content-length'));
  if (declared > maxBytes) {
    await response.body?.cancel().catch(() => {});
    throw new Error('Attachment is too large');
  }
  const reader = response.body?.getReader();
  if (!reader) return new Uint8Array();
  const chunks: Uint8Array[] = [];
  let length = 0;
  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    length += value.byteLength;
    if (length > maxBytes) {
      await reader.cancel().catch(() => {});
      throw new Error('Attachment is too large');
    }
    chunks.push(value);
  }
  const data = new Uint8Array(length);
  let offset = 0;
  for (const chunk of chunks) {
    data.set(chunk, offset);
    offset += chunk.byteLength;
  }
  return data;
}
