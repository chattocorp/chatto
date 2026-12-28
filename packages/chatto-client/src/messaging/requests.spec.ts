// @vitest-environment node
import { describe, expect, test, vi } from 'vitest';
import {
  Code,
  ConnectError,
  createClient,
  createRouterTransport,
  type ConnectRouter
} from '@connectrpc/connect';
import { AssetService } from '@chatto/api-types/api/v1/attachments_connect';
import type { BatchGetAssetsRequest } from '@chatto/api-types/api/v1/attachments_pb';
import { MessageService } from '@chatto/api-types/api/v1/messages_connect';
import { ThreadService } from '@chatto/api-types/api/v1/threads_connect';
import { MessageUIHandle, ui, validateGenUI } from '../index.js';
import {
  MessageUIPublicationState as State,
  type SetMessageUIRequest
} from '@chatto/api-types/api/v1/message_ui_pb';
import type { CreateMessageRequest } from '@chatto/api-types/api/v1/messages_pb';
import type { GetThreadEventsRequest } from '@chatto/api-types/api/v1/room_timeline_pb';
import { RoomKind } from '@chatto/api-types/api/v1/rooms_pb';
import { RealtimeEvent } from '@chatto/api-types/realtime/v1/realtime_pb';
import {
  conversationKey,
  MessagingRequests,
  replyDestination,
  type AssetAccess
} from './requests.js';
import { createDeliveryTracker } from './deliveries.js';

/** Request helpers for the viewer `bot`, answered by an in-memory Connect router. */
function requests(routes: (router: ConnectRouter) => void = () => {}, assets?: AssetAccess) {
  const transport = createRouterTransport(routes);
  const viewerId = vi.fn(async () => 'bot');
  return {
    viewerId,
    requests: new MessagingRequests(
      { service: (service) => createClient(service, transport) },
      viewerId,
      assets
    )
  };
}

function dmEvent(id = 'incoming', body = 'hello') {
  return new RealtimeEvent({
    id,
    actorId: 'human',
    event: {
      case: 'messagePosted',
      value: {
        roomId: 'room',
        roomKind: RoomKind.DM,
        bodyPlaintext: body,
        threadRootEventId: 'root'
      }
    }
  });
}

describe('messages', () => {
  test('replies in the thread of the prompting message and sends nothing after cancellation', async () => {
    const created: CreateMessageRequest[] = [];
    const { requests: api } = requests((router) =>
      router.service(MessageService, {
        createMessage(request) {
          created.push(request);
          return { message: { id: 'reply' } };
        }
      })
    );
    const message = (await api.addressedMessage(dmEvent()))!;
    expect(message.reasons).toEqual(['direct_message']);
    await expect(api.reply(message, 'hi')).resolves.toEqual({ ids: ['reply'] });
    expect(created[0]).toMatchObject({
      roomId: 'room',
      threadRootEventId: 'root',
      inReplyTo: 'incoming',
      body: 'hi'
    });
    await expect(
      api.reply(message, 'no', { signal: AbortSignal.abort(new Error('stop')) })
    ).rejects.toThrow();
    expect(created).toHaveLength(1);
  });

  test('splits long messages at 8000 code points and sends them in order', async () => {
    const bodies: string[] = [];
    const { requests: api } = requests((router) =>
      router.service(MessageService, {
        createMessage(request) {
          bodies.push(request.body);
          return { message: { id: `part-${bodies.length}` } };
        }
      })
    );
    await expect(
      api.postMessage({ roomId: 'room', threadRootId: 'root' }, '😀'.repeat(8001))
    ).resolves.toEqual({ ids: ['part-1', 'part-2'] });
    expect(bodies.map((body) => Array.from(body).length)).toEqual([8000, 1]);
    await api.postMessage({ roomId: 'room', threadRootId: 'root' }, '');
    expect(bodies).toHaveLength(3);
  });

  test('reports a message without text without a body', async () => {
    const { requests: api } = requests((router) =>
      router.service(MessageService, {
        getMessage: ({ eventId }) => ({
          message: {
            id: eventId,
            roomId: 'room',
            actorId: 'alice',
            body: eventId === 'text' ? 'hi' : ''
          }
        })
      })
    );
    await expect(api.getMessage({ roomId: 'room', messageId: 'files' })).resolves.toEqual({
      id: 'files',
      roomId: 'room',
      authorId: 'alice'
    });
    await expect(api.getMessage({ roomId: 'room', messageId: 'text' })).resolves.toMatchObject({
      body: 'hi'
    });
  });

  test('message reads expose attachment metadata without signed addresses', async () => {
    const { requests: api } = requests((router) =>
      router.service(MessageService, {
        getMessage: () => ({
          message: {
            id: 'image-message',
            roomId: 'room',
            actorId: 'human',
            attachments: [
              {
                id: 'image',
                filename: 'photo.png',
                contentType: 'image/png',
                assetUrl: { url: '/assets/private?ticket=secret' }
              }
            ]
          }
        })
      })
    );
    const message = await api.getMessage({ roomId: 'room', messageId: 'image-message' });
    expect(message?.attachments).toEqual([
      { id: 'image', filename: 'photo.png', contentType: 'image/png' }
    ]);
    expect(JSON.stringify(message)).not.toContain('ticket');
  });

  test('adds a reaction to the given message', async () => {
    const reactions: unknown[] = [];
    const { requests: api } = requests((router) =>
      router.service(MessageService, {
        addReaction(request) {
          reactions.push({ ...request });
          return {};
        }
      })
    );
    await api.addReaction({ roomId: 'room', messageId: 'm1' }, 'eyes');
    expect(reactions).toEqual([
      expect.objectContaining({ roomId: 'room', messageEventId: 'm1', emoji: 'eyes' })
    ]);
  });
});

describe('threads', () => {
  const posted = (id: string, actorId: string, body: string) => ({
    id,
    actorId,
    event: { case: 'messagePosted' as const, value: { message: { id, actorId, body } } }
  });

  test('reads the root and newest replies with names, then only newer messages', async () => {
    const reads: GetThreadEventsRequest[] = [];
    const { requests: api } = requests((router) =>
      router.service(ThreadService, {
        getThreadEvents(request) {
          reads.push(request);
          if (request.cursor.case !== 'after')
            return {
              page: {
                events: [posted('root', 'human', 'question'), posted('one', 'bot', 'answer')],
                hasOlder: true,
                endCursor: 'c1',
                includes: {
                  users: {
                    human: { login: 'alice', displayName: 'Alice Doe', bio: 'private' },
                    bot: { login: 'chatto_bot' }
                  }
                }
              }
            };
          return request.cursor.value === 'c1'
            ? {
                page: {
                  events: [posted('two', 'human', 'thanks')],
                  hasNewer: true,
                  endCursor: 'c2'
                }
              }
            : {
                page: {
                  events: [posted('three', 'human', 'bye')],
                  hasNewer: false,
                  endCursor: 'c3'
                }
              };
        }
      })
    );
    const location = { roomId: 'room', threadRootId: 'root' };
    const first = await api.readThread(location);
    expect(first).toEqual({
      messages: [
        {
          id: 'root',
          authorId: 'human',
          authorName: 'Alice Doe',
          authorLogin: 'alice',
          body: 'question',
          fromViewer: false
        },
        {
          id: 'one',
          authorId: 'bot',
          authorName: 'chatto_bot',
          authorLogin: 'chatto_bot',
          body: 'answer',
          fromViewer: true
        }
      ],
      cursor: 'c1',
      olderOmitted: true
    });
    expect(JSON.stringify(first)).not.toContain('private');
    const next = await api.readThread(location, { after: first.cursor });
    expect(next.messages.map(({ id, fromViewer }) => [id, fromViewer])).toEqual([
      ['two', false],
      ['three', false]
    ]);
    expect(next).toMatchObject({ cursor: 'c3', olderOmitted: false });
    expect(reads.map((request) => request.cursor.value)).toEqual([undefined, 'c1', 'c2']);
    expect(reads[0]?.limit).toBe(100);
  });

  test('rejects an empty cursor before any request', async () => {
    const { requests: api, viewerId } = requests();
    await expect(
      api.readThread({ roomId: 'room', threadRootId: 'root' }, { after: '' })
    ).rejects.toThrow('must not be empty');
    expect(viewerId).not.toHaveBeenCalled();
  });

  test('keeps the cursor of an up-to-date thread', async () => {
    const { requests: api } = requests((router) =>
      router.service(ThreadService, {
        getThreadEvents: () => ({ page: { events: [], hasNewer: false } })
      })
    );
    await expect(
      api.readThread({ roomId: 'room', threadRootId: 'root' }, { after: 'c3' })
    ).resolves.toEqual({ messages: [], cursor: 'c3', olderOmitted: false });
  });

  test('rejects pagination that does not advance', async () => {
    const { requests: api } = requests((router) =>
      router.service(ThreadService, {
        getThreadEvents: () => ({ page: { events: [], hasNewer: true, endCursor: 'same' } })
      })
    );
    await expect(
      api.readThread({ roomId: 'room', threadRootId: 'root' }, { after: 'same' })
    ).rejects.toThrow('did not advance');
  });
});

describe('attachments', () => {
  test('thread reads keep messages with attachments only and leave out deleted messages', async () => {
    const { requests: api } = requests((router) =>
      router.service(ThreadService, {
        getThreadEvents: () => ({
          page: {
            events: ['files', 'interactive', 'deleted'].map((id) => ({
              id,
              actorId: 'human',
              event: {
                case: 'messagePosted' as const,
                value: {
                  message: {
                    id,
                    actorId: 'human',
                    hasUi: id === 'interactive',
                    attachments:
                      id === 'interactive'
                        ? []
                        : [
                            {
                              id: `${id}-a`,
                              filename: 'shot.png',
                              contentType: 'image/png',
                              width: 800,
                              height: 600,
                              assetUrl: { url: '/assets/files/a?ticket=secret' }
                            }
                          ],
                    ...(id === 'deleted' ? { deletedAt: { seconds: 1n } } : {})
                  }
                }
              }
            }))
          }
        })
      })
    );
    const read = await api.readThread({ roomId: 'room', threadRootId: 'root' });
    expect(read.messages).toEqual([
      {
        id: 'files',
        authorId: 'human',
        body: '',
        attachments: [
          { id: 'files-a', filename: 'shot.png', contentType: 'image/png', width: 800, height: 600 }
        ],
        fromViewer: false
      },
      { id: 'interactive', authorId: 'human', body: '', hasUi: true, fromViewer: false }
    ]);
    expect(JSON.stringify(read)).not.toContain('ticket');
  });

  /** Request helpers with one asset, `a`, and a fetch that answers its addresses. */
  function withAsset(
    asset: { contentType: string; size: number },
    respond: (url: URL) => Response = () => new Response('content')
  ) {
    const lookups: BatchGetAssetsRequest[] = [];
    const fetch = vi.fn<typeof globalThis.fetch>(async (input) => respond(new URL(String(input))));
    const { requests: api } = requests(
      (router) =>
        router.service(AssetService, {
          batchGetAssets(request) {
            lookups.push(request);
            return {
              assets: [
                {
                  id: 'a',
                  filename: 'file',
                  contentType: asset.contentType,
                  size: BigInt(asset.size),
                  assetUrl: { url: '/assets/files/a?t=1' },
                  thumbnailAssetUrl: { url: '/assets/files/a/image/1600x1600/contain?t=2' }
                }
              ]
            };
          }
        }),
      { origin: 'https://chat.example', fetch }
    );
    return { api, fetch, lookups };
  }

  test('reads a resized image from the thumbnail address without credentials', async () => {
    const { api, fetch, lookups } = withAsset(
      { contentType: 'image/png', size: 50_000_000 },
      () => new Response(new Uint8Array([1, 2, 3]), { headers: { 'content-type': 'image/webp' } })
    );
    const content = await api.readAttachment(
      { roomId: 'room', attachmentId: 'a' },
      { maxImageSize: 1600 }
    );
    expect(content).toEqual({
      filename: 'file',
      contentType: 'image/webp',
      data: new Uint8Array([1, 2, 3])
    });
    expect(lookups[0]?.thumbnail).toMatchObject({ width: 1600, height: 1600 });
    const [url, init] = fetch.mock.calls[0]!;
    expect(String(url)).toBe('https://chat.example/assets/files/a/image/1600x1600/contain?t=2');
    expect(init?.redirect).toBe('error');
    expect(init?.headers).toBeUndefined();
  });

  test('reads other files from the original address with download=1', async () => {
    const { api, fetch } = withAsset({ contentType: 'text/plain', size: 7 });
    const content = await api.readAttachment({ roomId: 'room', attachmentId: 'a' });
    expect(new TextDecoder().decode(content.data)).toBe('content');
    expect(String(fetch.mock.calls[0]![0])).toBe(
      'https://chat.example/assets/files/a?t=1&download=1'
    );
  });

  test('rejects content above the limit, declared or streamed', async () => {
    const declared = withAsset({ contentType: 'text/plain', size: 10_000 });
    await expect(
      declared.api.readAttachment({ roomId: 'room', attachmentId: 'a' }, { maxBytes: 100 })
    ).rejects.toThrow('too large');
    expect(declared.fetch).not.toHaveBeenCalled();
    const streamed = withAsset(
      { contentType: 'text/plain', size: 1 },
      () => new Response('x'.repeat(200))
    );
    await expect(
      streamed.api.readAttachment({ roomId: 'room', attachmentId: 'a' }, { maxBytes: 100 })
    ).rejects.toThrow('too large');
  });

  test('requests absolute addresses from its own origin', async () => {
    const { requests: api, fetch } = assetOnly('https://public.example/assets/files/a?t=1');
    await api.readAttachment({ roomId: 'room', attachmentId: 'a' });
    expect(String(fetch.mock.calls[0]![0])).toBe(
      'https://chat.example/assets/files/a?t=1&download=1'
    );
  });

  test('rejects unexpected addresses, failed downloads, and missing assets', async () => {
    const unexpected = assetOnly('https://evil.example/steal?t=1');
    await expect(
      unexpected.requests.readAttachment({ roomId: 'room', attachmentId: 'a' })
    ).rejects.toThrow('unexpected attachment address');
    expect(unexpected.fetch).not.toHaveBeenCalled();
    const failed = withAsset(
      { contentType: 'text/plain', size: 1 },
      () => new Response('no', { status: 403 })
    );
    await expect(failed.api.readAttachment({ roomId: 'room', attachmentId: 'a' })).rejects.toThrow(
      'HTTP 403'
    );
    await expect(
      failed.api.readAttachment({ roomId: 'room', attachmentId: 'missing' })
    ).rejects.toThrow('not found');
    await expect(
      requests().requests.readAttachment({ roomId: 'room', attachmentId: 'a' })
    ).rejects.toThrow('cannot read attachment content');
  });

  /** Request helpers whose text asset `a` has the original address `url`. */
  function assetOnly(url: string) {
    const fetch = vi.fn<typeof globalThis.fetch>(async () => new Response('x'));
    return {
      fetch,
      ...requests(
        (router) =>
          router.service(AssetService, {
            batchGetAssets: () => ({
              assets: [{ id: 'a', contentType: 'text/plain', assetUrl: { url } }]
            })
          }),
        { origin: 'https://chat.example', fetch }
      )
    };
  }
});

describe('addressing', () => {
  const event = () =>
    new RealtimeEvent({
      id: 'incoming',
      actorId: 'human',
      event: {
        case: 'messagePosted',
        value: {
          roomId: 'room',
          roomKind: RoomKind.CHANNEL,
          bodyPlaintext: 'hello',
          threadRootEventId: 'root',
          inReplyTo: 'target'
        }
      }
    });

  /** Request helpers whose message lookup returns `message`. */
  function lookup(message?: {
    id: string;
    roomId: string;
    actorId?: string;
    threadRootEventId?: string;
  }) {
    const getMessage = vi.fn(() => ({ message }));
    const { requests: api } = requests((router) => router.service(MessageService, { getMessage }));
    return { api, getMessage };
  }

  test('disabled reply recognition makes no lookup', async () => {
    const { api, getMessage } = lookup();
    expect(await api.addressedMessage(event(), { reasons: ['mention'] })).toBeUndefined();
    expect(getMessage).not.toHaveBeenCalled();
  });

  test('recognizes direct messages and mentions without a lookup and keeps empty text', async () => {
    const { api, getMessage } = lookup();
    const incoming = event();
    if (incoming.event.case !== 'messagePosted') throw new Error('fixture');
    incoming.event.value.roomKind = RoomKind.DM;
    incoming.event.value.bodyPlaintext = '';
    expect(await api.addressedMessage(incoming)).toMatchObject({
      id: 'incoming',
      authorId: 'human',
      body: '',
      roomId: 'room',
      threadRootId: 'root',
      reasons: ['direct_message']
    });
    incoming.event.value.roomKind = RoomKind.CHANNEL;
    incoming.event.value.mentions = [
      { includesViewer: true, cause: { case: 'direct', value: {} } }
    ] as typeof incoming.event.value.mentions;
    expect((await api.addressedMessage(incoming))?.reasons).toEqual(['mention']);
    expect(getMessage).not.toHaveBeenCalled();
  });

  test('recognizes role, @here, and @all mentions only when enabled', async () => {
    const { api } = lookup();
    const incoming = event();
    if (incoming.event.case !== 'messagePosted') throw new Error('fixture');
    incoming.event.value.inReplyTo = '';
    incoming.event.value.mentions = (['role', 'here', 'all'] as const).map((kind) => ({
      includesViewer: true,
      cause: { case: kind, value: {} }
    })) as unknown as typeof incoming.event.value.mentions;
    // By default, mentions that only include the viewer do not address it.
    expect(await api.addressedMessage(incoming)).toBeUndefined();
    expect(
      (
        await api.addressedMessage(incoming, {
          reasons: ['role_mention', 'here_mention', 'all_mention']
        })
      )?.reasons
    ).toEqual(['role_mention', 'here_mention', 'all_mention']);
    expect((await api.addressedMessage(incoming, { reasons: ['here_mention'] }))?.reasons).toEqual([
      'here_mention'
    ]);
  });

  test('reports a mention by name together with @here only when both are enabled', async () => {
    const { api } = lookup();
    const incoming = event();
    if (incoming.event.case !== 'messagePosted') throw new Error('fixture');
    incoming.event.value.inReplyTo = '';
    incoming.event.value.mentions = [
      { includesViewer: true, cause: { case: 'here', value: {} } },
      { includesViewer: true, cause: { case: 'direct', value: {} } },
      // A mention without a known kind never addresses the viewer.
      { includesViewer: true, cause: { case: undefined } }
    ] as unknown as typeof incoming.event.value.mentions;
    expect((await api.addressedMessage(incoming))?.reasons).toEqual(['mention']);
    expect(
      (await api.addressedMessage(incoming, { reasons: ['mention', 'here_mention'] }))?.reasons
    ).toEqual(['here_mention', 'mention']);
  });

  test.each(['self', 'missing-text', 'missing-id', 'missing-actor', 'other-event', 'unaddressed'])(
    'ignores %s without a lookup',
    async (kind) => {
      const { api, getMessage } = lookup();
      const incoming = event();
      if (incoming.event.case !== 'messagePosted') throw new Error('fixture');
      if (kind === 'self') incoming.actorId = 'bot';
      if (kind === 'missing-text') incoming.event.value.bodyPlaintext = undefined;
      if (kind === 'missing-id') incoming.id = '';
      if (kind === 'missing-actor') incoming.actorId = '';
      if (kind === 'unaddressed') incoming.event.value.inReplyTo = '';
      if (kind === 'other-event') incoming.event = { case: undefined };
      expect(await api.addressedMessage(incoming)).toBeUndefined();
      expect(getMessage).not.toHaveBeenCalled();
    }
  );

  test.each(['valid', 'wrong-author', 'wrong-room', 'wrong-id', 'wrong-thread', 'missing'])(
    'verifies the replied-to message: %s',
    async (kind) => {
      const { api, getMessage } = lookup(
        kind === 'missing'
          ? undefined
          : {
              id: kind === 'wrong-id' ? 'different' : 'target',
              roomId: kind === 'wrong-room' ? 'different' : 'room',
              actorId: kind === 'wrong-author' ? 'human' : 'bot',
              threadRootEventId: kind === 'wrong-thread' ? 'different' : 'root'
            }
      );
      const result = await api.addressedMessage(event());
      if (kind === 'valid') expect(result?.reasons).toEqual(['reply']);
      else expect(result).toBeUndefined();
      expect(getMessage).toHaveBeenCalledOnce();
    }
  );

  test('recognizes replies to a thread root that the viewer wrote', async () => {
    const { api } = lookup({ id: 'target', roomId: 'room', actorId: 'bot' });
    const incoming = event();
    if (incoming.event.case !== 'messagePosted') throw new Error('fixture');
    incoming.event.value.threadRootEventId = 'target';
    expect((await api.addressedMessage(incoming))?.reasons).toEqual(['reply']);
  });

  test('rejects lookup failures and cancellation instead of ignoring the message', async () => {
    const { api, getMessage } = lookup();
    getMessage.mockImplementationOnce(() => {
      throw new ConnectError('lookup failed', Code.Unavailable);
    });
    await expect(api.addressedMessage(event())).rejects.toThrow('lookup failed');
    await expect(
      api.addressedMessage(event(), { signal: AbortSignal.abort(new Error('cancelled')) })
    ).rejects.toThrow('cancelled');
    expect(getMessage).toHaveBeenCalledOnce();
  });
});

describe('conversations and deliveries', () => {
  test('default keys isolate viewer, room, thread, and sender; root messages reply in their own thread', () => {
    const message = { id: 'root', roomId: 'room', authorId: 'human' };
    const key = conversationKey('bot', message);
    expect(replyDestination(message)).toEqual({
      roomId: 'room',
      threadRootId: 'root',
      inReplyTo: 'root'
    });
    expect(conversationKey('bot', { ...message, threadRootId: 'root' })).toBe(key);
    expect(conversationKey('other', message)).not.toBe(key);
    for (const override of [
      { roomId: 'other' },
      { threadRootId: 'other' },
      { authorId: 'other' }
    ]) {
      expect(conversationKey('bot', { ...message, ...override })).not.toBe(key);
    }
  });

  test('deliveries remain retryable until explicitly accepted, then expire', async () => {
    let now = 0;
    const tracker = createDeliveryTracker({ retentionMs: 10, now: () => now });
    const accept = async (register: () => Promise<void>) => {
      if (tracker.has('message')) return;
      await register();
      tracker.accept('message');
    };
    await expect(
      accept(async () => {
        throw new Error('disk');
      })
    ).rejects.toThrow('disk');
    expect(tracker.has('message')).toBe(false);
    const register = vi.fn().mockResolvedValue(undefined);
    await accept(register);
    await accept(register);
    expect(register).toHaveBeenCalledOnce();
    expect(createDeliveryTracker().has('message')).toBe(false);
    now = 10;
    await accept(register);
    expect(register).toHaveBeenCalledTimes(2);
  });

  test.each([0, -1, Infinity, NaN])('rejects invalid delivery retention: %s', (retentionMs) => {
    expect(() => createDeliveryTracker({ retentionMs })).toThrow('positive and finite');
  });
});

describe('message UI requests', () => {
  const target = { roomId: 'room', messageId: 'original', threadRootId: 'root' };
  const doc = ui.document(ui.text('Fallback'));
  const published = { state: State.MESSAGE_UI_PUBLICATION_STATE_AVAILABLE, revision: 'v1' };
  test('preserves the first document across retries and returns publication metadata', async () => {
    const wire: string[] = [];
    const { requests: api } = requests((router) =>
      router.service(MessageService, {
        createMessage(request) {
          wire.push(request.ui!.json);
          return { message: { id: 'posted' }, uiPublication: published };
        }
      })
    );
    const first = ui.document(ui.text('First'));
    const send = api.prepareMessage(target, 'Text', { ui: first });
    first.root = ui.divider();
    const result = { id: 'posted', publication: { status: 'available', revision: 'v1' } };
    await expect(send.send()).resolves.toEqual(result);
    expect(wire).toEqual([JSON.stringify(ui.document(ui.text('First')))]);
    await expect(api.postMessage(target, '', { ui: doc })).resolves.toEqual({
      ids: ['posted'],
      publication: result.publication
    });
    await expect(api.postMessage(target, 'a'.repeat(8001), { ui: doc })).rejects.toThrow(
      RangeError
    );
    await expect(api.postMessage(target, 'text', { ui: ui.document(ui.text('')) })).rejects.toThrow(
      TypeError
    );
    expect(wire).toHaveLength(2);
  });

  test('attaches, replaces or clears audiences atomically, and allows explicit reattachment', async () => {
    const writes: SetMessageUIRequest[] = [];
    let removed = false;
    const { requests: api } = requests((router) =>
      router.service(MessageService, {
        getMessageUIPublication() {
          if (removed || !writes.length) throw new ConnectError('absent', Code.NotFound);
          return {
            publication: published
          };
        },
        setMessageUI(req) {
          writes.push(req);
          return { publication: published };
        },
        deleteMessageUI() {
          removed = true;
          return {};
        }
      })
    );
    const handle = api.messageUI(target);
    expect(await handle.setShared(doc, { expectedRevision: null })).toEqual({
      status: 'available',
      revision: 'v1'
    });
    await handle.setPersonal('alice', doc);
    await handle.update([{ document: doc }, { userId: 'bob', document: null }], {
      expectedRevision: 'explicit'
    });
    await handle.clearPersonal('alice');
    await handle.clearShared();
    await handle.remove();
    await expect(handle.setShared(doc)).rejects.toThrow('expectedRevision: null');
    expect(writes.map((r) => r.expectedRevision)).toEqual([
      undefined,
      'v1',
      'explicit',
      'v1',
      'v1'
    ]);
    expect(writes.map((r) => r.changes.map((c) => [c.audience.case, c.operation.case]))).toEqual([
      [['shared', 'replace']],
      [['userId', 'replace']],
      [
        ['shared', 'replace'],
        ['userId', 'clear']
      ],
      [['userId', 'clear']],
      [['shared', 'clear']]
    ]);
    await handle.setShared(doc, { expectedRevision: null });
    expect(writes.at(-1)?.expectedRevision).toBeUndefined();
  });

  test('omits undefined optional properties in ordinary JSON objects', () => {
    expect(
      validateGenUI(ui.document(ui.button('Soup', { id: 'soup' }, { disabled: undefined })))
    ).toMatchObject({ ok: true });
  });

  test('reports a committed mutation when its result crosses a session boundary', async () => {
    let generation = 0;
    const transport = createRouterTransport((router) =>
      router.service(MessageService, {
        setMessageUI() {
          generation++;
          return { publication: published };
        },
        deleteMessageUI() {
          generation++;
          return {};
        },
        submitMessageUIAction() {
          generation++;
          return { interactionId: 'i' };
        }
      })
    );
    const handle = () =>
      new MessageUIHandle(createClient(MessageService, transport), target, () => generation);
    const committed = { mutationSucceeded: true };
    await expect(handle().setShared(doc, { expectedRevision: 'v' })).rejects.toMatchObject(
      committed
    );
    await expect(handle().remove()).rejects.toMatchObject(committed);
    await expect(handle().submit({ id: 'v', document: doc }, 'button')).rejects.toMatchObject(
      committed
    );
  });

  test('never publishes a missing personal target as shared', async () => {
    const handle = requests().requests.messageUI(target);
    const unknownId = new Map<string, string>().get('missing');
    await expect(handle.setPersonal(unknownId!, doc)).rejects.toThrow(TypeError);
    await expect(handle.clearPersonal('')).rejects.toThrow(TypeError);
    await expect(handle.update([{ userId: unknownId, document: doc }])).rejects.toThrow(TypeError);
  });

  test('requires explicit recovery and never retries conflicts', async () => {
    const attempts = vi.fn();
    const { requests: api } = requests((router) =>
      router.service(MessageService, {
        getMessageUIPublication() {
          return { publication: { state: State.MESSAGE_UI_PUBLICATION_STATE_UNAVAILABLE } };
        },
        setMessageUI(req) {
          attempts(req.expectedRevision);
          throw new ConnectError('stale', Code.Aborted);
        }
      })
    );
    const handle = api.messageUI(target);
    await expect(handle.setShared(doc)).rejects.toThrow('Recovery');
    await expect(handle.setShared(doc, { expectedRevision: null })).rejects.toMatchObject({
      code: Code.Aborted
    });
    expect(attempts).toHaveBeenCalledExactlyOnceWith(undefined);
  });

  test('returns fallback states for old servers, unavailable, invalid and future documents', async () => {
    const unsupported = requests((router) => router.service(MessageService, {})).requests.messageUI(
      target
    );
    expect(await unsupported.get()).toEqual({ status: 'unsupported' });
    expect(await unsupported.setShared(doc)).toEqual({ status: 'unsupported' });
    for (const [json, status] of [
      ['', 'unavailable'],
      ['{', 'unavailable'],
      ['{"version":2}', 'unsupported']
    ] as const) {
      const { requests: api } = requests((router) =>
        router.service(MessageService, {
          getMessageUI() {
            return { ui: json ? { view: { id: 'view', document: { json } } } : {} };
          }
        })
      );
      expect(await api.messageUI(target).get()).toEqual({ status });
    }
    for (const [code, status] of [
      [Code.PermissionDenied, 'removed'],
      [Code.NotFound, 'removed'],
      [Code.Unavailable, 'error']
    ] as const) {
      const { requests: api } = requests((router) =>
        router.service(MessageService, {
          getMessageUI() {
            throw new ConnectError('failed', code);
          }
        })
      );
      expect((await api.messageUI(target).get()).status).toBe(status);
    }
  });

  test('submits only the rendered identity and UUID, without automatic retries', async () => {
    const sent = vi.fn();
    const { requests: api } = requests((router) =>
      router.service(MessageService, {
        getMessageUI() {
          return { ui: { view: { id: 'view', document: { json: JSON.stringify(doc) } } } };
        },
        submitMessageUIAction(req) {
          sent(req.toJson());
          if (req.actionId === 'stale') throw new ConnectError('stale', Code.FailedPrecondition);
          return { interactionId: 'click' };
        }
      })
    );
    const handle = api.messageUI(target);
    const state = await handle.get();
    if (state.status !== 'available') throw new Error('Expected view');
    const idempotencyKey = crypto.randomUUID();
    expect(await handle.submit(state.view, 'vote', { idempotencyKey })).toEqual({
      interactionId: 'click'
    });
    expect(sent).toHaveBeenCalledWith({
      roomId: 'room',
      eventId: 'original',
      viewId: 'view',
      actionId: 'vote',
      idempotencyKey
    });
    await expect(handle.submit(state.view, 'stale')).rejects.toMatchObject({
      code: Code.FailedPrecondition
    });
    expect(sent).toHaveBeenCalledTimes(2);
  });
});
