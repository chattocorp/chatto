// @vitest-environment node
import { ui, genUIValues, type MessageUIState } from '../index.js';
import { emptyServerSession } from './sessions.js';
import { Timestamp } from '@bufbuild/protobuf';
import {
  BatchGetMessageUIsResponse,
  BatchGetMessageUIsRequest,
  SetMessageUIRequest
} from '@chatto/api-types/api/v1/message_ui_pb';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Code, ConnectError } from '@connectrpc/connect';
import { GetViewerResponse } from '@chatto/api-types/api/v1/viewer_pb';
import { RoomKind } from '@chatto/api-types/api/v1/rooms_pb';
import { CreateMessageRequest, CreateMessageResponse } from '@chatto/api-types/api/v1/messages_pb';
import { DirectoryMember } from '@chatto/api-types/api/v1/member_directory_pb';
import {
  RealtimeEvent,
  RealtimeRecovery,
  RealtimeSubscribe,
  RealtimeServerFrame,
  RealtimeInitialState
} from '@chatto/api-types/realtime/v1/realtime_pb';
import type { ConnectAPIConfig } from '../api/connect.js';
import type { CurrentUser } from '../api/viewer.js';
import type { RealtimeStatus } from '../messaging/types.js';

const mocks = vi.hoisted(() => ({
  viewer: vi.fn<(config: ConnectAPIConfig) => Promise<CurrentUser>>()
}));
vi.mock('../api/server.js', async (original) => ({
  ...(await original<typeof import('../api/server.js')>()),
  getPublicServerInfo: vi.fn(async () => ({ name: 'Chat', version: '0.5.0' }))
}));
vi.mock('../api/viewer.js', async (original) => ({
  ...(await original<typeof import('../api/viewer.js')>()),
  getCurrentUserViaConnect: mocks.viewer
}));

import { createClient, createOnDemandClient, type ChattoClient } from '../client.js';
import { RealtimeProjectionUpdate } from '../realtime/eventBus.js';
import { setRealtimeSocketFactoryForTests } from './realtimeTransport.js';
import { inertRealtimeSocket } from '../testing/inertSocket.js';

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

/** Requests that the stubbed server received, as `Service/Method` and body. */
let received: { method: string; body: Uint8Array }[] = [];
let client: ChattoClient;

beforeEach(() => {
  received = [];
  mocks.viewer.mockReset().mockResolvedValue({ id: 'bot', login: 'bot' } as CurrentUser);
  setRealtimeSocketFactoryForTests(inertRealtimeSocket);
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init: RequestInit) => {
      const method = new URL(url).pathname.split('.').pop()!;
      received.push({ method, body: new Uint8Array(init.body as ArrayBuffer) });
      const body =
        method === 'ViewerService/GetViewer'
          ? new Uint8Array(new GetViewerResponse({ user: { profile: { id: 'bot' } } }).toBinary())
          : method === 'MessageService/CreateMessage'
            ? new Uint8Array(new CreateMessageResponse({ message: { id: 'reply' } }).toBinary())
            : new Uint8Array();
      return new Response(body, { headers: { 'Content-Type': 'application/proto' } });
    })
  );
  client = createClient();
});

afterEach(() => {
  client.close();
  setRealtimeSocketFactoryForTests(null);
  vi.unstubAllGlobals();
});

/** A ready connection with controls for its realtime stream. */
async function connection() {
  const connection = client.connect({ serverUrl: 'https://chat.example', apiKey: 'key' });
  await connection.ready();
  await vi.waitFor(() => expect(client.realtime.getBus(connection.serverId)).toBeDefined());
  const bus = client.realtime.getBus(connection.serverId)!;
  return {
    connection,
    emit: (event: RealtimeEvent) => bus.publish(new RealtimeProjectionUpdate({ event })),
    reset: () => bus.publish(new RealtimeProjectionUpdate({ reset: true })),
    setStatus: (status: 'connected' | 'connecting' | 'disconnected') =>
      connection.connection.setRealtimeConnectionStatus(status)
  };
}

it('keeps eager notification updates after a consumer releases with createClient', async () => {
  const { connection: server, emit } = await connection();
  await server.completeRealtimeCatchUp('quiet');
  expect(server.notifications.hasLoaded).toBe(true);
  const release = server.notifications.retain();
  release();
  emit(new RealtimeEvent({ event: { case: 'notificationOccurrencesChanged', value: {} } }));
  await server.waitForRealtimeReconciliation();
  expect(
    received.filter(({ method }) => method.endsWith('/ListNotificationOccurrences'))
  ).toHaveLength(2);
});

it('repairs on-demand state at a live-only boundary without a snapshot frame', async () => {
  client.close();
  client = createOnDemandClient();
  type Socket = ReturnType<NonNullable<Parameters<typeof setRealtimeSocketFactoryForTests>[0]>>;
  const sockets: Socket[] = [];
  const subscriptions: RealtimeSubscribe[] = [];
  setRealtimeSocketFactoryForTests(() => {
    const socket: Socket = {
      ...inertRealtimeSocket(),
      readyState: 1,
      send(data) {
        subscriptions.push(RealtimeSubscribe.fromBinary(data));
      }
    };
    sockets.push(socket);
    return socket;
  });
  const { connection: server } = await connection();
  const snapshots = vi.fn();
  const resets = vi.fn();
  const deleted = vi.fn();
  server.onSnapshot(snapshots);
  server.onReset(resets);
  server.onUserDeleted(deleted);
  const boundary = async (cursor: string, recovery: RealtimeRecovery) => {
    sockets.at(-1)!.onmessage?.({
      data: new RealtimeServerFrame({
        frame: { case: 'caughtUp', value: { cursor, recovery } }
      }).toBinary()
    });
    await vi.waitFor(() => expect(server.status).toBe('connected'));
  };
  sockets[0].onopen?.();
  const release = server.roomList.retain();
  await boundary('first', RealtimeRecovery.LIVE_ONLY);
  expect(server.roomList.hasLoaded).toBe(true);
  expect(resets).toHaveBeenCalledExactlyOnceWith({ privacy: true, retainView: false });
  expect(snapshots).toHaveBeenCalledExactlyOnceWith({ gap: false });

  server.connection.forceReconnect('resume');
  await vi.waitFor(() => expect(sockets).toHaveLength(2));
  sockets[1].onopen?.();
  await boundary('second', RealtimeRecovery.RESUMED);
  expect(snapshots).toHaveBeenCalledOnce();
  server.projection.users.set('deleted', new DirectoryMember({ user: { id: 'deleted' } }));
  const files = vi.spyOn(server.rooms.files('open'), 'refreshRetained');
  await server.waitForRealtimeReconciliation();
  const lost = vi.fn();
  server.onRoomAccessLost(lost);
  server.connection.forceReconnect('missed deletion');
  await vi.waitFor(() => expect(sockets).toHaveLength(3));
  sockets[2].onopen?.();
  await boundary('third', RealtimeRecovery.LIVE_ONLY);
  expect(subscriptions.map((s) => s.initialState)).toEqual(
    Array(3).fill(RealtimeInitialState.LIVE_ONLY)
  );
  expect(subscriptions.map((s) => s.resumeCursor)).toEqual([undefined, 'first', 'second']);
  expect(snapshots).toHaveBeenLastCalledWith({ gap: true });
  expect(resets).toHaveBeenLastCalledWith({ privacy: false, retainView: true });
  expect(deleted).toHaveBeenCalledWith('deleted');
  expect(server.projection.users.has('deleted')).toBe(false);
  expect(lost).toHaveBeenCalledWith(expect.objectContaining({ roomId: 'open' }));
  expect(files).not.toHaveBeenCalled();
  release();
});

it('loads notifications only while retained with createOnDemandClient', async () => {
  client.close();
  client = createOnDemandClient();
  const { connection: server, emit } = await connection();
  const lists = () =>
    received.filter(({ method }) => method.endsWith('/ListNotificationOccurrences'));
  await server.completeRealtimeCatchUp('quiet');
  expect(lists()).toHaveLength(0);
  const release = server.notifications.retain();
  await server.waitForRealtimeReconciliation();
  expect(lists()).toHaveLength(1);
  expect(server.notifications.hasLoaded).toBe(true);
  release();
  emit(new RealtimeEvent({ event: { case: 'notificationOccurrencesChanged', value: {} } }));
  await server.waitForRealtimeReconciliation();
  expect(lists()).toHaveLength(1);
});

describe('consumeEvents', () => {
  it('handles events in order, reports status and gaps, and stops on abort', async () => {
    const { connection: chatto, emit, reset, setStatus } = await connection();
    const controller = new AbortController();
    const handled: string[] = [];
    const statuses: RealtimeStatus[] = [];
    let release!: () => void;
    const consuming = chatto.consumeEvents({
      signal: controller.signal,
      onStatus: (status) => statuses.push(status),
      async onEvent(event) {
        handled.push(event.id);
        if (event.id === 'first') await new Promise<void>((resolve) => (release = resolve));
      }
    });
    reset(); // the initial snapshot
    chatto.realtimeSync.markCaughtUp('first', 0, RealtimeRecovery.SNAPSHOT);
    setStatus('connected');
    emit(dmEvent('first'));
    emit(dmEvent('second'));
    await vi.waitFor(() => expect(handled).toEqual(['first']));
    release();
    await vi.waitFor(() => expect(handled).toEqual(['first', 'second']));
    // A replacement snapshot after a connected stream is a gap. It is
    // reported with the next `ready`, not while the snapshot loads.
    reset();
    expect(statuses.at(-1)).toEqual({ state: 'ready', gap: false });
    setStatus('connecting');
    chatto.realtimeSync.markCaughtUp('next', 0, RealtimeRecovery.SNAPSHOT);
    setStatus('connected');
    expect(statuses).toEqual([
      { state: 'connecting' },
      { state: 'ready', gap: false },
      { state: 'reconnecting' },
      { state: 'ready', gap: true }
    ]);
    controller.abort();
    await consuming;
  });

  it('resolves at once, without a status, for a signal that already aborted', async () => {
    const { connection: chatto } = await connection();
    const onStatus = vi.fn();
    await expect(
      chatto.consumeEvents({ signal: AbortSignal.abort(), onStatus, onEvent: () => {} })
    ).resolves.toBeUndefined();
    expect(onStatus).not.toHaveBeenCalled();
  });

  it('resolves when the connection closes and reports no reconnect', async () => {
    const { connection: chatto } = await connection();
    const statuses: string[] = [];
    const consuming = chatto.consumeEvents({
      onStatus: ({ state }) => statuses.push(state),
      onEvent: () => {}
    });
    chatto.close();
    await expect(consuming).resolves.toBeUndefined();
    expect(statuses).toEqual(['connecting']);
  });

  it.each(['session', 'protocol'] as const)(
    'rejects when the connection cannot deliver events: %s',
    async (end) => {
      const { connection: chatto } = await connection();
      const statuses: string[] = [];
      const consuming = chatto.consumeEvents({
        onStatus: ({ state }) => statuses.push(state),
        onEvent: () => {}
      });
      if (end === 'session') client.registry.handleAuthenticationRequired(chatto.serverId);
      else chatto.connection.markRealtimeUnsupported();
      await expect(consuming).rejects.toThrow(
        end === 'session' ? 'ended the session' : 'realtime protocol'
      );
      expect(statuses).toEqual(['connecting']);
    }
  );

  it('reports no reconnect for a session that ends right after the stream closed', async () => {
    const { connection: chatto, setStatus } = await connection();
    setStatus('connected');
    const statuses: string[] = [];
    const consuming = chatto.consumeEvents({
      onStatus: ({ state }) => statuses.push(state),
      onEvent: () => {}
    });
    // As the transport does: session handlers queue the end, then the stream
    // reports that it is disconnected.
    queueMicrotask(() => client.registry.handleAuthenticationRequired(chatto.serverId));
    setStatus('disconnected');
    await expect(consuming).rejects.toThrow('ended the session');
    expect(statuses).toEqual(['ready']);
  });

  it('drops the backlog and reports a gap behind a slow handler', async () => {
    const { connection: chatto, emit, setStatus } = await connection();
    const controller = new AbortController();
    const handled: string[] = [];
    const statuses: RealtimeStatus[] = [];
    let release!: () => void;
    const consuming = chatto.consumeEvents({
      signal: controller.signal,
      onStatus: (status) => statuses.push(status),
      async onEvent(event) {
        handled.push(event.id);
        if (event.id === 'event-0') await new Promise<void>((resolve) => (release = resolve));
      }
    });
    setStatus('connected');
    emit(dmEvent('event-0'));
    await vi.waitFor(() => expect(handled).toEqual(['event-0']));
    for (let index = 1; index < 1003; index++) emit(dmEvent(`event-${index}`));
    expect(statuses).toContainEqual({ state: 'ready', gap: true });
    release();
    await vi.waitFor(() => expect(handled.at(-1)).toBe('event-1002'));
    expect(handled).toHaveLength(3);
    controller.abort();
    await consuming;
  });

  it('rejects with the error of a failing status or event handler', async () => {
    const { connection: chatto, emit, setStatus } = await connection();
    const failingStatus = chatto.consumeEvents({
      onStatus: () => {
        throw new Error('status handler failed');
      },
      onEvent: () => {}
    });
    expect(() => setStatus('connected')).not.toThrow();
    await expect(failingStatus).rejects.toThrow('status handler failed');

    const controller = new AbortController();
    const removed = vi.spyOn(controller.signal, 'removeEventListener');
    const failingEvent = chatto.consumeEvents({
      signal: controller.signal,
      onEvent: () => Promise.reject(new Error('handler failed'))
    });
    emit(dmEvent());
    await expect(failingEvent).rejects.toThrow('handler failed');
    expect(removed).toHaveBeenCalledWith('abort', expect.any(Function));
  });

  it('keeps events from before ready() for the first consumer and reports a gap to a later one', async () => {
    let identify!: (user: CurrentUser) => void;
    mocks.viewer.mockReturnValueOnce(new Promise((resolve) => (identify = resolve)));
    const chatto = client.connect({ serverUrl: 'https://chat.example', apiKey: 'key' });
    await vi.waitFor(() => expect(client.realtime.getBus(chatto.serverId)).toBeDefined());
    const bus = client.realtime.getBus(chatto.serverId)!;
    bus.publish(new RealtimeProjectionUpdate({ event: dmEvent('before-ready') }));
    identify({ id: 'bot', login: 'bot' } as CurrentUser);
    await chatto.ready();
    chatto.connection.setRealtimeConnectionStatus('connected');

    const handled: string[] = [];
    const statuses: RealtimeStatus[] = [];
    for (const expectedGap of [false, true]) {
      const controller = new AbortController();
      const consuming = chatto.consumeEvents({
        signal: controller.signal,
        onStatus: (status) => statuses.push(status),
        onEvent: (event) => {
          handled.push(event.id);
        }
      });
      await vi.waitFor(() => expect(statuses.at(-1)).toEqual({ state: 'ready', gap: expectedGap }));
      controller.abort();
      await consuming;
    }
    expect(handled).toEqual(['before-ready']);
  });
});

describe('run startup', () => {
  it('waits through an unreachable server until the viewer loads', async () => {
    vi.useFakeTimers();
    const logged = vi.spyOn(console, 'error').mockImplementation(() => {});
    try {
      mocks.viewer.mockRejectedValueOnce(new TypeError('fetch failed'));
      const chatto = client.connect({ serverUrl: 'https://chat.example', apiKey: 'key' });
      let settled = false;
      const statuses: RealtimeStatus[] = [];
      const running = chatto
        .run(() => {}, { onStatus: (status) => statuses.push(status) })
        .finally(() => (settled = true));
      await vi.advanceTimersByTimeAsync(30_000);
      expect(settled).toBe(false);
      // Startup reports each failed attempt, and never the same plain status twice in a row.
      expect(statuses[0]).toEqual({ state: 'connecting' });
      expect(statuses[1]).toMatchObject({
        state: 'connecting',
        error: expect.objectContaining({ message: expect.stringContaining('viewer') })
      });
      const plain = statuses.map((status) =>
        status.state !== 'ready' && !status.error ? status.state : JSON.stringify(status)
      );
      expect(plain.some((status, index) => index > 0 && status === plain[index - 1])).toBe(false);
      expect(chatto.viewerId).toBe('bot');
      chatto.close();
      await vi.advanceTimersByTimeAsync(0);
      await expect(running).resolves.toBeUndefined();
    } finally {
      logged.mockRestore();
      vi.useRealTimers();
    }
  });

  it('resolves when the connection closes before the viewer loads', async () => {
    mocks.viewer.mockReturnValueOnce(new Promise(() => {}));
    const chatto = client.connect({ serverUrl: 'https://chat.example', apiKey: 'key' });
    const running = chatto.run(() => {});
    chatto.close();
    await expect(running).resolves.toBeUndefined();
  });

  it('rejects when the server rejects the key', async () => {
    mocks.viewer.mockImplementation(async () => {
      throw new ConnectError('authentication required', Code.Unauthenticated);
    });
    const chatto = client.connect({ serverUrl: 'https://chat.example', apiKey: 'revoked' });
    await expect(chatto.run(() => {})).rejects.toThrow('rejected the API key');
  });
});

describe('run', () => {
  it('aborts a running handler when the server ends the session', async () => {
    const { connection: chatto, emit } = await connection();
    let aborted: Promise<unknown> | undefined;
    const running = chatto.run((ctx) => {
      aborted = new Promise((resolve) =>
        ctx.signal.addEventListener('abort', () => resolve(ctx.signal.reason), { once: true })
      );
      return aborted.then(() => undefined);
    });
    emit(dmEvent());
    await vi.waitFor(() => expect(aborted).toBeDefined());
    client.registry.handleAuthenticationRequired(chatto.serverId);
    await expect(aborted).resolves.toMatchObject({ message: expect.stringContaining('ended') });
    await expect(running).rejects.toThrow('ended the session');
  });

  it('answers addressed messages through the context and skips the rest', async () => {
    const { connection: chatto, emit } = await connection();
    const contexts: { key: string; body: string }[] = [];
    const running = chatto.run(async (ctx) => {
      contexts.push({ key: ctx.conversationKey, body: ctx.message.body });
      expect(ctx.viewerId).toBe('bot');
      expect(ctx.server).toBe(chatto);
      await expect(ctx.reply(`You said: ${ctx.message.body}`)).resolves.toEqual({
        ids: ['reply']
      });
    });
    emit(new RealtimeEvent({ id: 'own', actorId: 'bot', event: dmEvent().event }));
    emit(dmEvent('incoming', 'hello'));
    await vi.waitFor(() => expect(contexts).toHaveLength(1));
    await vi.waitFor(() =>
      expect(received.map(({ method }) => method)).toContain('MessageService/CreateMessage')
    );
    const created = CreateMessageRequest.fromBinary(
      received.find(({ method }) => method === 'MessageService/CreateMessage')!.body
    );
    expect(created).toMatchObject({
      roomId: 'room',
      threadRootEventId: 'root',
      inReplyTo: 'incoming',
      body: 'You said: hello'
    });
    expect(contexts[0]!.key).toBe(JSON.stringify(['bot', 'room', 'root', 'human']));
    chatto.close();
    await expect(running).resolves.toBeUndefined();
  });

  it('aborts the context signal when the connection closes', async () => {
    const { connection: chatto, emit } = await connection();
    let aborted: Promise<void> | undefined;
    const running = chatto.run((ctx) => {
      aborted = new Promise((resolve) =>
        ctx.signal.addEventListener('abort', () => resolve(), { once: true })
      );
      return aborted;
    });
    emit(dmEvent());
    await vi.waitFor(() => expect(aborted).toBeDefined());
    chatto.close();
    await aborted;
    await expect(running).resolves.toBeUndefined();
  });

  it('reports handler failures to onError and keeps running, or rejects without it', async () => {
    const { connection: chatto, emit } = await connection();
    const errors: string[] = [];
    const controller = new AbortController();
    const handled: string[] = [];
    const running = chatto.run(
      (ctx) => {
        handled.push(ctx.message.id);
        if (ctx.message.id === 'first') throw new Error('handler failed');
      },
      {
        signal: controller.signal,
        onError: (error, event) => errors.push(`${event.id}: ${(error as Error).message}`)
      }
    );
    emit(dmEvent('first'));
    emit(dmEvent('second'));
    await vi.waitFor(() => expect(handled).toEqual(['first', 'second']));
    expect(errors).toEqual(['first: handler failed']);
    controller.abort();
    await running;

    const strict = chatto.run(() => {
      throw new Error('strict failure');
    });
    // The new loop subscribes after ready() resolves.
    await new Promise((resolve) => setTimeout(resolve, 0));
    emit(dmEvent('third'));
    await expect(strict).rejects.toThrow('strict failure');
  });
});

describe('request helpers', () => {
  it('send the server and context requests to their services', async () => {
    const { connection: chatto, emit } = await connection();
    const destination = { roomId: 'room', threadRootId: 'root' };
    const methods = () => received.map(({ method }) => method);

    await expect(chatto.createMessage(destination, 'hi')).resolves.toEqual({ id: 'reply' });
    await expect(chatto.postMessage(destination, 'hi')).resolves.toEqual({ ids: ['reply'] });
    await chatto.addReaction({ roomId: 'room', messageId: 'm1' }, '👍');
    await chatto.refreshTyping(destination);
    await expect(chatto.withTyping(destination, async () => 'done')).resolves.toBe('done');
    await expect(chatto.getMessage({ roomId: 'room', messageId: 'm1' })).resolves.toBeUndefined();
    await expect(chatto.readThread(destination)).rejects.toThrow('did not return the thread page');
    await expect(chatto.addressedMessage(dmEvent('direct'))).resolves.toMatchObject({
      id: 'direct',
      body: 'hello'
    });
    expect(methods()).toEqual([
      'MessageService/CreateMessage',
      'MessageService/CreateMessage',
      'MessageService/AddReaction',
      'RoomService/RefreshTypingIndicator',
      'RoomService/RefreshTypingIndicator',
      'MessageService/GetMessage',
      'ThreadService/GetThreadEvents'
    ]);

    received = [];
    const handled = new Promise<void>((resolve, reject) => {
      void chatto
        .run(async (ctx) => {
          await ctx.addReaction('👀');
          await ctx.refreshTyping();
          await ctx.withTyping(async () => undefined);
          await expect(ctx.readThread()).rejects.toThrow('did not return the thread page');
          resolve();
        })
        .catch(reject);
    });
    await new Promise((resolve) => setTimeout(resolve, 0));
    emit(dmEvent('incoming'));
    await handled;
    expect(methods()).toEqual([
      'MessageService/AddReaction',
      'RoomService/RefreshTypingIndicator',
      'RoomService/RefreshTypingIndicator',
      'ThreadService/GetThreadEvents'
    ]);
  });
});

describe('GenUI', () => {
  const target = { roomId: 'room', messageId: 'reply' };
  const doc = ui.document(
    ui.stack(
      ui.text('Lunch?', 'heading'),
      ui.row(ui.button('Soup', { id: 'vote', data: { choice: 1 } })),
      ui.divider(),
      ui.meter('Votes', { value: 0, max: 1 })
    )
  );
  const json = JSON.stringify(doc);
  function click(dataJson?: string) {
    return new RealtimeEvent({
      actorId: 'alice',
      createdAt: Timestamp.fromDate(new Date(0)),
      event: {
        case: 'messageUiInteractionRequested',
        value: {
          roomId: 'room',
          messageEventId: 'reply',
          interactionId: 'click',
          view: { id: 'view', document: { json } },
          actionId: 'vote',
          dataJson
        }
      }
    });
  }

  it('handles messages and private actions in order with the original reply as target', async () => {
    const { connection: server, emit } = await connection();
    const seen: unknown[] = [];
    const listener = vi.fn();
    const stop = server.onInteraction(listener);
    const running = server.run({
      async onMessage(ctx) {
        seen.push(await ctx.reply('Lunch?', { ui: doc }));
      },
      async onInteraction(ctx) {
        seen.push(ctx.interaction);
        await ctx.ui.setPersonal(ctx.interaction.actorId, ui.document(ui.text('Soup')), {
          expectedRevision: 'r'
        });
      }
    });
    emit(dmEvent());
    emit(click('{"choice":1}'));
    await vi.waitFor(() =>
      expect(received.some((r) => r.method.endsWith('/SetMessageUI'))).toBe(true)
    );
    expect(seen).toEqual([
      { ids: ['reply'], publication: { status: 'unsupported' } },
      {
        ...target,
        actorId: 'alice',
        createdAt: new Date(0).toISOString(),
        id: 'click',
        view: { id: 'view', document: doc },
        action: { id: 'vote', data: { choice: 1 } }
      }
    ]);
    expect(listener).toHaveBeenCalledWith(seen[1]);
    stop();
    const sent = CreateMessageRequest.fromBinary(
      received.find((r) => r.method.endsWith('/CreateMessage'))!.body
    );
    expect(sent.ui?.json).toBe(json);
    expect(sent.inReplyTo).toBe('incoming');
    const change = SetMessageUIRequest.fromBinary(
      received.find((r) => r.method.endsWith('/SetMessageUI'))!.body
    );
    expect(change).toMatchObject({
      roomId: 'room',
      eventId: 'reply',
      expectedRevision: 'r',
      changes: [{ audience: { case: 'userId', value: 'alice' } }]
    });
    server.close();
    await running;
  });

  it('reports invalid action data and keeps listening', async () => {
    const { connection: server, emit } = await connection();
    const onError = vi.fn(),
      onInteraction = vi.fn();
    const running = server.run({ onInteraction }, { onError });
    emit(dmEvent());
    emit(click('{'));
    emit(click('null'));
    emit(click());
    await vi.waitFor(() => expect(onInteraction).toHaveBeenCalledOnce());
    expect(onError).toHaveBeenCalledTimes(2);
    server.close();
    await running;
  });

  it('shares cleared fields, survives unmount, and drops edits on a new form identity', async () => {
    const { connection: server } = await connection();
    const field = ui.input('name', 'Name', { value: 'Default' });
    const form = ui.form('first', field);
    let current = form;
    const calls = batchServer(() => JSON.stringify(ui.document(current)));
    const handle = server.messageUI(target);
    let state: MessageUIState = { status: 'loading' };
    const listen = () =>
      handle.subscribe((next) => {
        state = next;
      });
    function value() {
      if (state.status !== 'available') return;
      return genUIValues(current, state.edits).name;
    }
    const answer = async (index: number) => {
      await vi.waitFor(() => expect(calls[index]).toBeDefined());
      calls[index]!.answer(String(index));
      await vi.waitFor(() => expect(state).toMatchObject({ view: { id: String(index) } }));
    };
    let stop = listen();
    await answer(0);
    expect(value()).toBe('Default');
    const echo = server.messageUI(target);
    echo.edit(form, field, '');
    expect(value()).toBe('');
    stop();
    current = ui.form('first', ui.input('name', 'Name', { value: 'New' }));
    stop = listen();
    await answer(1);
    expect(value()).toBe('');
    current = ui.form('second', field);
    handle.refresh();
    await answer(2);
    expect(value()).toBe('Default');
    handle.edit(current, field, 'Local');
    stop();
    server.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({
          actorId: 'bot',
          event: { case: 'userLeftRoom', value: { roomId: 'room' } }
        })
      })
    );
    stop = listen();
    await answer(3);
    expect(value()).toBe('Default');
    stop();
  });

  it.each([
    { mounted: true, instance: 'new', expected: 'Default' },
    { mounted: false, instance: 'new', expected: 'Default' },
    { mounted: true, instance: 'original', expected: 'Private' },
    { mounted: false, instance: 'original', expected: 'Private' },
    { mounted: true, instance: '', expected: 'Default' }
  ])(
    'restores drafts only for the same attachment after reconnect ($mounted, $instance)',
    async ({ mounted, instance, expected }) => {
      const { connection: server, setStatus } = await connection();
      const field = ui.input('name', 'Name', { value: 'Default' });
      const form = ui.form('first', field);
      const calls = batchServer(() => JSON.stringify(ui.document(form)));
      const handle = server.messageUI(target);
      const values: string[] = [];
      const listen = () =>
        handle.subscribe((state) => {
          if (state.status === 'available') values.push(genUIValues(form, state.edits).name!);
        });
      let stop = listen();
      await vi.waitFor(() => expect(calls).toHaveLength(1));
      calls[0]!.answer('first');
      await vi.waitFor(() => expect(values.at(-1)).toBe('Default'));
      handle.edit(form, field, 'Private');
      expect(values.at(-1)).toBe('Private');
      if (!mounted) stop();
      setStatus('connecting');
      setStatus('connected');
      if (!mounted) stop = listen();
      await vi.waitFor(() => expect(calls).toHaveLength(2));
      calls[1]!.answer('second', instance);
      await vi.waitFor(() => expect(values).toHaveLength(3));
      expect(values.at(-1)).toBe(expected);
      stop();
    }
  );

  it('keeps edits when a late presence notice refers to the same instance', async () => {
    const { connection: server, emit } = await connection();
    const field = ui.input('name', 'Name');
    const form = ui.form('first', field);
    const calls = batchServer(() => JSON.stringify(ui.document(form)));
    const handle = server.messageUI(target);
    const listener = vi.fn();
    const stop = handle.subscribe(listener);
    await vi.waitFor(() => expect(calls).toHaveLength(1));
    calls[0]!.answer('first');
    await vi.waitFor(() =>
      expect(listener).toHaveBeenLastCalledWith(expect.objectContaining({ status: 'available' }))
    );
    handle.edit(form, field, 'Private');
    emit(
      new RealtimeEvent({
        event: {
          case: 'messageUiChanged',
          value: { roomId: target.roomId, messageEventId: target.messageId, presenceChanged: true }
        }
      })
    );
    await vi.waitFor(() => expect(calls).toHaveLength(2));
    calls[1]!.answer('second');
    await vi.waitFor(() =>
      expect(listener).toHaveBeenLastCalledWith(
        expect.objectContaining({ view: expect.objectContaining({ id: 'second' }) })
      )
    );
    expect(genUIValues(form, listener.mock.lastCall![0].edits).name).toBe('Private');
    stop();
  });

  it('keeps a choice across layouts and drops a withdrawn option or a newly invalid empty edit', async () => {
    const { connection: server } = await connection();
    const options = [
      { value: 'am', label: 'Morning' },
      { value: 'pm', label: 'Afternoon' }
    ];
    const field = ui.choice('slot', 'Slot', options);
    let form = ui.form('f', field);
    const calls = batchServer(() => JSON.stringify(ui.document(form)));
    const handle = server.messageUI(target);
    let value: string | undefined;
    const stop = handle.subscribe((state) => {
      if (state.status === 'available') value = genUIValues(form, state.edits).slot;
    });
    async function answer(i: number, expected: string) {
      await vi.waitFor(() => expect(calls[i]).toBeDefined());
      calls[i]!.answer(String(i));
      await vi.waitFor(() => expect(value).toBe(expected));
    }
    await answer(0, '');
    handle.edit(form, field, 'am');
    form = ui.form('f', { ...field, appearance: 'select' });
    handle.refresh();
    await answer(1, 'am');
    form = ui.form('f', { ...field, options: options.slice(1), value: 'pm' });
    handle.refresh();
    await answer(2, 'pm');
    handle.edit(form, field, '');
    expect(value).toBe('');
    form = ui.form('f', { ...field, required: true, value: 'pm' });
    handle.refresh();
    await answer(3, 'pm');
    stop();
    server.close();
  });

  it('updates the live draft in place and isolates superseded views', async () => {
    const { connection: server } = await connection();
    const field = ui.input('name', 'Name');
    const form = ui.form('first', field);
    const calls = batchServer(() => JSON.stringify(ui.document(form)));
    const handle = server.messageUI(target);
    let loaded = false;
    const seen: string[] = [];
    const drafts: ReadonlyMap<string, string>[] = [];
    const stop = handle.subscribe((state) => {
      if (state.status !== 'available') return;
      loaded = true;
      if (!state.edits) return;
      seen.push(genUIValues(form, state.edits).name!);
      drafts.push(state.edits);
    });
    await vi.waitFor(() => expect(calls).toHaveLength(1));
    calls[0]!.answer('one');
    await vi.waitFor(() => expect(loaded).toBe(true));
    handle.edit(form, field, 'A');
    handle.edit(form, field, 'AB');
    expect(seen).toEqual(['', 'A', 'AB']);
    expect(drafts[1]).toBe(drafts[2]);
    expect(drafts[0]).toBe(drafts[1]);
    handle.refresh();
    await vi.waitFor(() => expect(calls).toHaveLength(2));
    calls[1]!.answer('two');
    await vi.waitFor(() => expect(drafts.at(-1)).not.toBe(drafts[0]));
    handle.edit(form, field, 'ABC');
    expect(seen.at(-1)).toBe('ABC');
    expect(genUIValues(form, drafts[0]).name).toBe('AB');
    stop();
  });

  function batchServer(document = () => json) {
    const calls: { ids: string[]; answer: (viewId?: string, instanceId?: string) => void }[] = [];
    vi.stubGlobal('fetch', async (url: string, init: RequestInit) => {
      if (url.endsWith('/SubmitMessageUIAction'))
        return new Response(JSON.stringify({ code: 'failed_precondition', message: 'stale' }), {
          status: 400,
          headers: { 'Content-Type': 'application/json' }
        });
      if (!url.endsWith('/BatchGetMessageUIs'))
        return new Response(new Uint8Array(), { headers: { 'Content-Type': 'application/proto' } });
      const { eventIds: ids } = BatchGetMessageUIsRequest.fromBinary(
        new Uint8Array(init.body as ArrayBuffer)
      );
      return new Promise<Response>((resolve) =>
        calls.push({
          ids,
          answer(viewId, instanceId = 'original') {
            const body = new BatchGetMessageUIsResponse({
              uis: viewId
                ? [
                    {
                      eventId: 'reply',
                      instanceId,
                      view: { id: viewId, document: { json: document() } }
                    }
                  ]
                : []
            });
            resolve(
              new Response(new Uint8Array(body.toBinary()), {
                headers: { 'Content-Type': 'application/proto' }
              })
            );
          }
        })
      );
    });
    return calls;
  }

  it('shares reads, ignores superseded responses and refreshes on a cursor resume', async () => {
    const { connection: server, emit, setStatus } = await connection();
    setStatus('connected');
    const calls = batchServer();
    const states: MessageUIState[] = [];
    const handle = server.messageUI(target);
    const stop = handle.subscribe((s) => states.push(s));
    const other = vi.fn();
    const release = server.messageUI({ ...target, messageId: 'other' }).subscribe(other);
    const duplicate = handle.subscribe(vi.fn());
    expect(states).toEqual([{ status: 'loading' }]);
    await vi.waitFor(() => expect(calls[0]?.ids).toEqual(['reply', 'other']));
    emit(
      new RealtimeEvent({
        event: { case: 'messageUiChanged', value: { roomId: 'room', messageEventId: 'reply' } }
      })
    );
    await vi.waitFor(() => expect(calls[1]?.ids).toEqual(['reply']));
    calls[1]!.answer('new');
    await vi.waitFor(() => expect(states.at(-1)).toMatchObject({ view: { id: 'new' } }));
    calls[0]!.answer('old');
    await vi.waitFor(() => expect(other).toHaveBeenLastCalledWith({ status: 'removed' }));
    expect(states.at(-1)).toMatchObject({ view: { id: 'new' } });
    release();
    duplicate();
    const beforeRefresh = states.length;
    setStatus('connecting');
    setStatus('connected');
    expect(states).toHaveLength(beforeRefresh);
    expect(states.at(-1)).toMatchObject({
      status: 'available',
      view: { id: 'new' }
    });
    await vi.waitFor(() => expect(calls[2]?.ids).toEqual(['reply']));
    calls[2]!.answer('after');
    await vi.waitFor(() => expect(states.at(-1)).toMatchObject({ view: { id: 'after' } }));
    emit(
      new RealtimeEvent({
        event: {
          case: 'messageUiChanged',
          value: { roomId: 'room', messageEventId: 'reply', presenceChanged: true }
        }
      })
    );
    await vi.waitFor(() => expect(calls[3]?.ids).toEqual(['reply']));
    calls[3]!.answer();
    await vi.waitFor(() => expect(states.at(-1)).toEqual({ status: 'removed' }));
    emit(
      new RealtimeEvent({
        event: {
          case: 'messageUiChanged',
          value: { roomId: 'room', messageEventId: 'reply', presenceChanged: true }
        }
      })
    );
    await vi.waitFor(() => expect(calls[4]?.ids).toEqual(['reply']));
    calls[4]!.answer('reattached');
    await vi.waitFor(() => expect(states.at(-1)).toMatchObject({ view: { id: 'reattached' } }));
    stop();
    stop();
  });

  it('reloads mounted views on stale submission without sending another click', async () => {
    const { connection: server } = await connection();
    const calls = batchServer();
    const handle = server.messageUI(target);
    const states: MessageUIState[] = [];
    const stop = handle.subscribe((s) => states.push(s));
    await vi.waitFor(() => expect(calls).toHaveLength(1));
    calls[0]!.answer('old');
    await vi.waitFor(() => expect(states.at(-1)?.status).toBe('available'));
    await expect(handle.submit({ id: 'old', document: doc }, 'vote')).rejects.toMatchObject({
      code: Code.FailedPrecondition
    });
    await vi.waitFor(() => expect(calls).toHaveLength(2));
    calls[1]!.answer('new');
    await vi.waitFor(() => expect(states.at(-1)).toMatchObject({ view: { id: 'new' } }));
    stop();
  });

  it('clears private results on lost membership, even across a reconnect', async () => {
    const { connection: server, setStatus } = await connection();
    const calls = batchServer();
    const listener = vi.fn();
    const stop = server.messageUI(target).subscribe(listener);
    await vi.waitFor(() => expect(calls).toHaveLength(1));
    calls[0]!.answer('private');
    await vi.waitFor(() =>
      expect(listener).toHaveBeenLastCalledWith(expect.objectContaining({ status: 'available' }))
    );
    server.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({
          actorId: 'bot',
          event: { case: 'userLeftRoom', value: { roomId: 'room' } }
        })
      })
    );
    expect(listener).toHaveBeenLastCalledWith({ status: 'removed' });
    setStatus('connecting');
    setStatus('connected');
    await Promise.resolve();
    expect(listener).toHaveBeenLastCalledWith({ status: 'removed' });
    stop();
  });

  it('keeps API-key subscriptions through the first snapshot and allows manual retry', async () => {
    const server = client.connect({ serverUrl: 'https://chat.example', apiKey: 'key' });
    const handle = server.messageUI(target);
    const listener = vi.fn();
    vi.stubGlobal(
      'fetch',
      async () =>
        new Response(JSON.stringify({ code: 'internal', message: 'failed' }), {
          status: 500,
          headers: { 'Content-Type': 'application/json' }
        })
    );
    const stop = handle.subscribe(listener);
    server.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ reset: true, privacyReset: true })
    );
    await vi.waitFor(() =>
      expect(listener).toHaveBeenLastCalledWith(expect.objectContaining({ status: 'error' }))
    );
    const calls = batchServer();
    handle.refresh();
    await vi.waitFor(() => expect(calls).toHaveLength(1));
    calls[0]!.answer('ready');
    await vi.waitFor(() =>
      expect(listener).toHaveBeenLastCalledWith(expect.objectContaining({ status: 'available' }))
    );
    stop();
  });

  it('keeps queued clicks and the active API-key handler through resyncs', async () => {
    const { connection: server, emit } = await connection();
    const resync = () =>
      server.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({ reset: true, privacyReset: true })
      );
    emit(click());
    resync();
    const handled = vi.fn();
    const running = server.run({
      async onInteraction(ctx) {
        resync();
        await ctx.ui.setPersonal(ctx.interaction.actorId, doc, { expectedRevision: 'v' });
        handled();
      }
    });
    await vi.waitFor(() => expect(handled).toHaveBeenCalledOnce());
    server.close();
    await running;
  });

  function renewableServer() {
    client.registry.addServer(
      {
        id: 'renewable',
        url: 'https://chat.example',
        name: 'chat',
        iconUrl: null,
        addedAt: Date.now()
      },
      {
        ...emptyServerSession(),
        token: 'renewable',
        refreshToken: 'renew',
        accessTokenExpiresAt: Date.now() + 3600000,
        refreshTokenExpiresAt: Date.now() + 7200000
      }
    );
    return client.registry.getStore('renewable');
  }

  it('discards private clicks queued before a renewable session resets', async () => {
    const server = renewableServer();
    const registered = vi.spyOn(server, 'onEvent');
    server.retainEvents();
    const enqueue = registered.mock.calls[0]![0];
    enqueue(click());
    server.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ reset: true, privacyReset: true })
    );
    enqueue(dmEvent());
    const seen: string[] = [];
    const controller = new AbortController();
    await server.consumeEvents({
      signal: controller.signal,
      onEvent(event) {
        seen.push(event.event.case ?? '');
        if (event.event.case === 'messagePosted') controller.abort();
      }
    });
    expect(seen).toEqual(['messagePosted']);
  });

  it('discards in-flight reads and invalidates renewable handles on privacy reset', async () => {
    const server = renewableServer();
    const calls = batchServer();
    const handle = server.messageUI(target);
    const listener = vi.fn();
    const stop = handle.subscribe(listener);
    await vi.waitFor(() => expect(calls).toHaveLength(1));
    server.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ reset: true, privacyReset: true })
    );
    expect(listener).toHaveBeenLastCalledWith({ status: 'removed' });
    expect(() => handle.subscribe(listener)).toThrow();
    await expect(handle.get()).rejects.toThrow();
    const next = server.messageUI(target).subscribe(listener);
    await vi.waitFor(() => expect(calls).toHaveLength(2));
    calls[0]!.answer('private');
    calls[1]!.answer('current');
    await vi.waitFor(() =>
      expect(listener).toHaveBeenLastCalledWith(
        expect.objectContaining({ view: { id: 'current', document: doc } })
      )
    );
    expect(listener).not.toHaveBeenCalledWith(
      expect.objectContaining({ view: { id: 'private', document: doc } })
    );
    stop();
    next();
  });
});
