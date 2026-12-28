import { afterEach, beforeEach, describe, it, expect, vi } from 'vitest';
import { effect } from '../../reactivity/index.js';
import type { ServerConnection } from '../../server/serverConnection.js';
import {
  roomTimelinePageToEventConnectionPage,
  type EventConnectionPage,
  type RoomTimelineAPI
} from '../../api/roomTimeline.js';
import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import { Timestamp } from '@bufbuild/protobuf';
import {
  RoomMessagePosted,
  RoomTimelineEvent,
  RoomTimelinePage
} from '@chatto/api-types/api/v1/room_timeline_pb';
import { Message } from '@chatto/api-types/api/v1/message_types_pb';
import { TimelineEventKind, type TimelineEventView } from '../../timeline/timelineEvents.js';
import { RoomThreadingMode } from '../../util/roomThreading.js';
import {
  FOLLOWING_WINDOW_RETAINED,
  FOLLOWING_WINDOW_TRIM_THRESHOLD,
  MessagesStore
} from './MessagesStore.js';
import { Code, ConnectError, StaleResponseError } from '../../api/connect.js';

/** A jump result that shows the target event. */
const shown = { status: expect.stringMatching(/^(shown|loaded)$/) };
/** A jump result that does not show the target event. */
const notShown = { status: expect.stringMatching(/^(missing|superseded)$/) };

class FakeQueryClient {
  reconnectCount = 0;
  queryMock: ReturnType<typeof vi.fn>;

  constructor(queryData: unknown = null) {
    const queryDataQueue = Array.isArray(queryData) ? [...queryData] : null;
    this.queryMock = vi.fn(() => ({
      toPromise: async () => {
        const data =
          queryDataQueue === null
            ? queryData
            : queryDataQueue.length > 1
              ? queryDataQueue.shift()
              : queryDataQueue[0];
        const resolvedData = await Promise.resolve(data);
        if (isLegacyAsyncResult(resolvedData)) return resolvedData;
        return { data: resolvedData, error: null };
      }
    }));
  }
}

function isLegacyAsyncResult(value: unknown): value is { data: unknown; error: unknown } {
  return typeof value === 'object' && value !== null && ('data' in value || 'error' in value);
}

async function settle() {
  for (let i = 0; i < 5; i++) {
    await Promise.resolve();
  }
}

/** Deliver a fixture through the same cursor-bound read used by live snapshot catch-up. */
async function hydrateRoomPage(
  store: MessagesStore,
  timeline: RoomTimelineAPI,
  page: RoomTimelinePage
) {
  vi.mocked(timeline.getRoomEvents).mockResolvedValueOnce(
    roomTimelinePageToEventConnectionPage(page)
  );
  await store.hydrateRealtimeProjection('fixture-cursor', () => true, true);
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
}

function threadMessageEvent(id: string, threadRootEventId: string | null = null) {
  const offsetSeconds = Number(id.replace(/\D/g, '')) || 0;
  return {
    id,
    createdAt: new Date(Date.UTC(2026, 4, 27, 0, 0, offsetSeconds)).toISOString(),
    actorId: 'u1',
    actor: null,
    event: {
      kind: TimelineEventKind.MessagePosted,
      roomId: 'room-1',
      body: id,
      attachments: [],
      linkPreview: null,
      updatedAt: null,
      inReplyTo: null,
      threadRootEventId,
      echoOfEventId: null,
      echoFromThreadRootEventId: null,
      channelEchoEventId: null,
      replyCount: 0,
      lastReplyAt: null,
      threadParticipants: [],
      viewerIsFollowingThread: null,
      reactions: []
    }
  };
}

const messageAuthor = {
  id: 'u1',
  login: 'author',
  displayName: 'Author',
  deleted: false,
  avatarUrl: null,
  presenceStatus: 0
};

function messageWithReaction(id: string, emoji: string) {
  const event = threadMessageEvent(id);
  return {
    ...event,
    event: {
      ...event.event,
      reactions: [
        {
          emoji,
          count: 1,
          hasReacted: false,
          users: []
        }
      ]
    }
  };
}

function messageWithReactionState(
  id: string,
  reaction: {
    emoji: string;
    count: number;
    hasReacted: boolean;
    users?: { id: string; displayName: string }[];
  }
) {
  const event = threadMessageEvent(id);
  return {
    ...event,
    event: {
      ...event.event,
      reactions: [
        {
          users: [],
          ...reaction
        }
      ]
    }
  };
}

function reactionsOf(event: { event?: { kind?: string; reactions?: unknown[] } | null }) {
  if (event.event?.kind !== TimelineEventKind.MessagePosted) {
    throw new Error('expected message event');
  }
  return event.event.reactions ?? [];
}

function threadMessageWithReaction(id: string, threadRootEventId: string, emoji: string) {
  const event = threadMessageEvent(id, threadRootEventId);
  return {
    ...event,
    event: {
      ...event.event,
      reactions: [
        {
          emoji,
          count: 1,
          hasReacted: false,
          users: []
        }
      ]
    }
  };
}

function roomSystemEvent(
  id: string,
  kind:
    | typeof TimelineEventKind.UserJoinedRoom
    | typeof TimelineEventKind.UserLeftRoom
    | typeof TimelineEventKind.RoomUpdated
    | typeof TimelineEventKind.RoomArchived
    | typeof TimelineEventKind.RoomUnarchived
    | typeof TimelineEventKind.RoomThreadingModeChanged
    | typeof TimelineEventKind.CallStarted
    | typeof TimelineEventKind.CallEnded,
  actor: unknown = null
) {
  return {
    id,
    createdAt: '2026-05-27T00:00:01Z',
    actorId: 'u1',
    actor,
    event: {
      kind,
      roomId: 'room-1',
      callId:
        kind === TimelineEventKind.CallStarted || kind === TimelineEventKind.CallEnded
          ? 'call-1'
          : undefined,
      threadingMode:
        kind === TimelineEventKind.RoomThreadingModeChanged
          ? RoomThreadingMode.ENCOURAGED
          : undefined
    }
  };
}

function roomEventsResult({
  events,
  startCursor,
  endCursor,
  hasOlder,
  hasNewer
}: {
  events: unknown[];
  startCursor: string | null;
  endCursor: string | null;
  hasOlder: boolean;
  hasNewer: boolean;
}) {
  return {
    room: {
      events: {
        events,
        startCursor,
        endCursor,
        hasOlder,
        hasNewer
      }
    }
  };
}

function fakeTimelineAPI(overrides: Partial<RoomTimelineAPI> = {}): RoomTimelineAPI {
  return {
    getRoomEvents: vi.fn(async () => ({
      events: [],
      startCursor: null,
      endCursor: null,
      hasOlder: false,
      hasNewer: false
    })),
    getRoomEventsAround: vi.fn(async () => ({
      events: [],
      startCursor: null,
      endCursor: null,
      hasOlder: false,
      hasNewer: false
    })),
    getMessage: vi.fn(async () => null),
    getThreadEvents: vi.fn(async () => ({
      events: [],
      startCursor: null,
      endCursor: null,
      hasOlder: false,
      hasNewer: false
    })),
    getThreadEventsAround: vi.fn(async () => ({
      events: [],
      startCursor: null,
      endCursor: null,
      hasOlder: false,
      hasNewer: false
    })),
    ...overrides
  };
}

function emptyPage(): EventConnectionPage {
  return {
    events: [],
    startCursor: null,
    endCursor: null,
    hasOlder: false,
    hasNewer: false
  };
}

function pageFromEvent(event: unknown): EventConnectionPage {
  return {
    events: event ? [event as never] : [],
    startCursor: null,
    endCursor: null,
    hasOlder: false,
    hasNewer: false
  };
}

function projectedMessagePage(id: string): RoomTimelinePage {
  return new RoomTimelinePage({
    events: [
      new RoomTimelineEvent({
        id,
        actorId: 'u1',
        createdAt: Timestamp.fromDate(new Date('2026-06-01T12:00:00Z')),
        event: {
          case: 'messagePosted',
          value: new RoomMessagePosted({
            message: new Message({
              id,
              roomId: 'room-1',
              actorId: 'u1',
              createdAt: Timestamp.fromDate(new Date('2026-06-01T12:00:00Z')),
              body: id
            })
          })
        }
      })
    ]
  });
}

async function resolveFakeResult(
  fake: FakeQueryClient,
  label: string,
  variables: unknown,
  options?: unknown
) {
  const query = fake.queryMock as unknown as (
    label: string,
    variables: unknown,
    options?: unknown
  ) => {
    toPromise(): Promise<{ data: unknown; error: unknown }>;
  };
  const result = await query(label, variables, options).toPromise();
  if (result.error) throw result.error;
  return result.data as {
    room?: {
      events?: EventConnectionPage;
      eventsAround?: EventConnectionPage;
      event?: unknown;
    };
  };
}

function timelineFromFixtures(fake: FakeQueryClient): RoomTimelineAPI {
  return {
    async getRoomEvents(input) {
      const label = input.before
        ? 'timeline:before'
        : input.after
          ? 'timeline:after'
          : 'timeline:latest';
      const data = await resolveFakeResult(fake, label, input, { requestPolicy: 'network-only' });
      return data.room?.events ?? emptyPage();
    },
    async getRoomEventsAround(input) {
      const data = await resolveFakeResult(fake, 'timeline:around', input, {
        requestPolicy: 'network-only'
      });
      return data.room?.eventsAround ?? pageFromEvent(data.room?.event);
    },
    async getMessage(input) {
      const data = await resolveFakeResult(fake, 'timeline:message-link', input, {
        requestPolicy: 'network-only'
      });
      return (data.room?.event as never) ?? null;
    },
    async getThreadEvents(input) {
      const data = await resolveFakeResult(fake, 'timeline:thread-latest', input);
      return data.room?.events ?? emptyPage();
    },
    async getThreadEventsAround(input) {
      const data = await resolveFakeResult(fake, 'timeline:thread-around', input, {
        requestPolicy: 'network-only'
      });
      return data.room?.eventsAround ?? pageFromEvent(data.room?.event);
    }
  };
}

describe('MessagesStore — room lifecycle ownership', () => {
  it('applies a shared summary without overwriting content edits or newer summaries', async () => {
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      fakeTimelineAPI()
    );
    await settle();
    const row = threadMessageEvent('root');
    const root = { ...row, event: { ...row.event, threadExists: true, replyCount: 2 } };
    store.ingestEvent(root);
    const first = store.captureThreadSummaries().get('root')!;
    const second = store.captureThreadSummaries().get('root')!;
    // A content edit must neither block the summary nor be undone by its read.
    store.events = [{ ...root, event: { ...root.event, body: 'edited while reading' } }];
    second({ ...root, event: { ...root.event, replyCount: 0 } });
    first({ ...root, event: { ...root.event, replyCount: 1 } });
    expect(store.getEventById('root')?.event).toMatchObject({
      replyCount: 0,
      body: 'edited while reading'
    });
    store.dispose();
  });

  it.each(['reset', 'dispose', 'access loss'])(
    'discards a late thread summary after %s',
    async (boundary) => {
      const store = new MessagesStore(
        new FakeQueryClient() as unknown as ServerConnection,
        () => null,
        { roomId: 'room-1' },
        fakeTimelineAPI()
      );
      await settle();
      const row = threadMessageEvent('root');
      const root = { ...row, event: { ...row.event, threadExists: true, replyCount: 2 } };
      store.ingestEvent(root);
      const apply = store.captureThreadSummaries().get('root')!;
      if (boundary === 'reset') store.resetProjectionState();
      else if (boundary === 'dispose') store.dispose();
      else store.clearForAccessRevocation();
      apply({ ...root, event: { ...root.event, replyCount: 0 } });
      expect(store.getEventById('root')?.event).not.toMatchObject({ replyCount: 0 });
      store.dispose();
    }
  );

  it('preserves a shared message update when an older initial page arrives', async () => {
    const pending = deferred<EventConnectionPage>();
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      fakeTimelineAPI({ getRoomEvents: vi.fn(() => pending.promise) })
    );
    const row = threadMessageEvent('m1');
    const edited = { ...row, event: { ...row.event, body: 'edited' } };
    store.captureMessageReconciliation(new Set(['m1']))('m1', edited, true);
    pending.resolve(pageFromEvent(row));
    await vi.waitFor(() => expect(store.isInitialLoading).toBe(false));
    expect(store.getEventById('m1')?.event).toMatchObject({ body: 'edited' });
    store.dispose();
  });

  it('does not overwrite a newer local change with a shared read', async () => {
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      fakeTimelineAPI()
    );
    await settle();
    const row = threadMessageEvent('m1');
    store.ingestEvent(row);
    const apply = store.captureMessageReconciliation(new Set(['m1']));
    store.events = [{ ...row, event: { ...row.event, body: 'newer' } }];
    apply('m1', { ...row, event: { ...row.event, body: 'older' } }, false);
    expect(store.getEventById('m1')?.event).toMatchObject({ body: 'newer' });
    store.dispose();
  });

  it('fingerprints only the reconciled rows', async () => {
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      fakeTimelineAPI()
    );
    await settle();
    const row = threadMessageEvent('m1');
    const toJSON = vi.fn(() => ({}));
    const unrelated = Object.assign(threadMessageEvent('m2'), { toJSON });
    store.ingestEvent(row);
    store.ingestEvent(unrelated);
    const apply = store.captureMessageReconciliation(new Set(['m1']));
    apply('m1', { ...row, event: { ...row.event, body: 'edited' } }, false);
    expect(store.getEventById('m1')?.event).toMatchObject({ body: 'edited' });
    expect(toJSON).not.toHaveBeenCalled();
    store.dispose();
  });

  it('scrubs both parties of invitation activity on account deletion', () => {
    const fake = new FakeQueryClient();
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );
    const invite: TimelineEventView = {
      id: 'invite',
      createdAt: new Date().toISOString(),
      actorId: 'u1',
      actor: {
        id: 'u1',
        login: 'alice',
        displayName: 'Alice',
        presenceStatus: PresenceStatus.ONLINE
      },
      event: {
        kind: TimelineEventKind.RoomInvitationCreated,
        roomId: 'room-1',
        recipient: {
          id: 'u2',
          login: 'bob',
          displayName: 'Bob',
          presenceStatus: PresenceStatus.OFFLINE
        }
      }
    };
    store.ingestEvent(invite);
    store.scrubUserReferences('u2');
    expect(store.events[0]).toMatchObject({ actorId: 'u1', event: { recipient: null } });
    store.scrubUserReferences('u1');
    expect(store.events[0]?.actor).toBeNull();
    store.dispose();
  });

  it('scrubs the remover without turning a removal into a voluntary leave', () => {
    const fake = new FakeQueryClient();
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );
    store.events = [
      {
        ...roomSystemEvent('leave', TimelineEventKind.UserLeftRoom),
        actor: null,
        event: {
          kind: TimelineEventKind.UserLeftRoom,
          roomId: 'room-1',
          removedBy: {
            id: 'u2',
            login: 'bob',
            displayName: 'Bob',
            presenceStatus: PresenceStatus.OFFLINE
          }
        }
      }
    ];
    store.scrubUserReferences('u2');
    expect(store.events[0]).toMatchObject({ actorId: 'u1', event: { removedBy: null } });
    store.dispose();
  });

  it('scrubs deleted-user actors, thread participants, and reaction previews', () => {
    const fake = new FakeQueryClient();
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );
    const message = threadMessageEvent('m1');
    store.events = [
      {
        ...message,
        actorId: 'deleted-user',
        actor: { id: 'deleted-user', displayName: 'Alice' },
        event: {
          ...message.event,
          threadParticipants: [
            { id: 'deleted-user', displayName: 'Alice' },
            { id: 'remaining-user', displayName: 'Bob' }
          ],
          reactions: [
            {
              emoji: 'heart',
              count: 2,
              hasReacted: false,
              users: [
                { id: 'deleted-user', displayName: 'Alice' },
                { id: 'remaining-user', displayName: 'Bob' }
              ]
            }
          ]
        }
      } as never
    ];

    store.scrubUserReferences('deleted-user');

    expect(store.events[0]).toMatchObject({
      actorId: 'deleted-user',
      actor: null,
      event: {
        threadParticipants: [{ id: 'remaining-user', displayName: 'Bob' }],
        reactions: [
          {
            count: 2,
            users: [{ id: 'remaining-user', displayName: 'Bob' }]
          }
        ]
      }
    });
    store.dispose();
  });

  it('makes the messages of a deleted user tombstones, also for later rows', () => {
    const fake = new FakeQueryClient();
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );
    const authored = (id: string, actorId: string) => {
      const message = threadMessageEvent(id);
      return {
        ...message,
        actorId,
        actor: { id: actorId, displayName: actorId },
        event: { ...message.event, body: `text of ${id}` }
      } as never;
    };
    store.events = [authored('m1', 'deleted-user'), authored('m2', 'remaining-user')];

    store.scrubUserReferences('deleted-user');

    const deleted = store.getEventById('m1')?.event as { body: unknown; deletedAt: unknown };
    expect(deleted.body).toBeNull();
    expect(deleted.deletedAt).toEqual(expect.any(String));
    expect(store.getEventById('m2')?.event).toMatchObject({ body: 'text of m2' });
    expect(
      (store.getEventById('m2')?.event as { deletedAt?: unknown }).deletedAt ?? null
    ).toBeNull();

    // A read that started before the deletion must not restore the content.
    store.ingestEvent(authored('m3', 'deleted-user'));
    expect(store.getEventById('m3')?.event).toMatchObject({ body: null });
    expect(JSON.stringify(store.events)).not.toContain('text of m1');
    expect(JSON.stringify(store.events)).not.toContain('text of m3');
    store.dispose();
  });

  it('scrubs deleted-user render data from off-window preview events', async () => {
    const preview = threadMessageEvent('preview');
    const deletedUserPreview = {
      ...preview,
      actorId: 'deleted-user',
      actor: {
        id: 'deleted-user',
        login: 'alice',
        displayName: 'Alice',
        presenceStatus: PresenceStatus.OFFLINE
      },
      event: {
        ...preview.event,
        threadParticipants: [
          {
            id: 'deleted-user',
            login: 'alice',
            displayName: 'Alice',
            presenceStatus: PresenceStatus.OFFLINE
          },
          {
            id: 'remaining-user',
            login: 'bob',
            displayName: 'Bob',
            presenceStatus: PresenceStatus.OFFLINE
          }
        ],
        reactions: [
          {
            emoji: 'heart',
            count: 2,
            hasReacted: false,
            users: [
              { id: 'deleted-user', displayName: 'Alice' },
              { id: 'remaining-user', displayName: 'Bob' }
            ]
          }
        ]
      }
    };
    const timeline = fakeTimelineAPI({
      getMessage: vi.fn(async () => deletedUserPreview)
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();
    await store.ensureEvent('preview');

    store.scrubUserReferences('deleted-user');

    expect(store.getEventById('preview')).toMatchObject({
      actorId: 'deleted-user',
      actor: null,
      event: {
        threadParticipants: [{ id: 'remaining-user', displayName: 'Bob' }],
        reactions: [
          {
            count: 2,
            users: [{ id: 'remaining-user', displayName: 'Bob' }]
          }
        ]
      }
    });
    store.dispose();
  });

  it('rejects an in-flight preview captured before deleted-user scrubbing', async () => {
    type PreviewMessage = Awaited<ReturnType<RoomTimelineAPI['getMessage']>>;
    const pendingRead = deferred<PreviewMessage>();
    const timeline = fakeTimelineAPI({
      getMessage: vi.fn(() => pendingRead.promise)
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();

    const loading = store.ensureEvent('preview');
    store.scrubUserReferences('deleted-user');
    pendingRead.resolve({
      ...threadMessageEvent('preview'),
      actorId: 'deleted-user',
      actor: {
        id: 'deleted-user',
        login: 'alice',
        displayName: 'Alice',
        presenceStatus: PresenceStatus.OFFLINE
      }
    });
    await loading;

    expect(store.getEventById('preview')).toBeUndefined();
    store.dispose();
  });

  it('does not let optimistic reaction rollbacks restore scrubbed users', async () => {
    const deletedReactionUser = { id: 'deleted-user', displayName: 'Alice' };
    const mainEvent = messageWithReactionState('main', {
      emoji: 'heart',
      count: 1,
      hasReacted: false,
      users: [deletedReactionUser]
    });
    const previewEvent = messageWithReactionState('preview', {
      emoji: 'heart',
      count: 1,
      hasReacted: false,
      users: [deletedReactionUser]
    });
    const timeline = fakeTimelineAPI({
      getMessage: vi.fn(async () => previewEvent)
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();
    store.events = [mainEvent as never];
    await store.ensureEvent('preview');

    const mainOptimistic = store.beginOptimisticReaction({
      messageEventId: 'main',
      emoji: 'heart',
      action: 'add'
    });
    const previewOptimistic = store.beginOptimisticReaction({
      messageEventId: 'preview',
      emoji: 'heart',
      action: 'add'
    });
    store.scrubUserReferences('deleted-user');

    mainOptimistic.rollback();
    previewOptimistic.rollback();

    expect(reactionsOf(store.getEventById('main')!)).toMatchObject([{ users: [] }]);
    expect(reactionsOf(store.getEventById('preview')!)).toMatchObject([{ users: [] }]);
    store.dispose();
  });

  it('scrubs deleted users from a primary timeline response that resolves later', async () => {
    type AroundPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEventsAround']>>;
    const pendingRead = deferred<AroundPage>();
    const timeline = fakeTimelineAPI({
      getRoomEventsAround: vi.fn(() => pendingRead.promise)
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();
    store.events = [threadMessageEvent('main') as never];
    const refreshing = store.refreshCurrentWindow('main');

    store.scrubUserReferences('deleted-user');
    const stale = threadMessageEvent('main');
    pendingRead.resolve(
      pageFromEvent({
        ...stale,
        actorId: 'deleted-user',
        actor: { id: 'deleted-user', displayName: 'Alice' },
        event: {
          ...stale.event,
          threadParticipants: [{ id: 'deleted-user', displayName: 'Alice' }],
          reactions: [
            {
              emoji: 'heart',
              count: 1,
              hasReacted: false,
              users: [{ id: 'deleted-user', displayName: 'Alice' }]
            }
          ]
        }
      })
    );
    await refreshing;

    expect(store.getEventById('main')).toMatchObject({
      actor: null,
      event: { threadParticipants: [], reactions: [{ users: [] }] }
    });
    store.dispose();
  });

  it('reports a successful jump when the target is already loaded', async () => {
    const fake = new FakeQueryClient();
    const timeline = fakeTimelineAPI();
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();
    store.events = [threadMessageEvent('m1') as never];
    const jumped = await store.jumpToMessage('m1');

    expect(jumped).toMatchObject(shown);
    expect(timeline.getRoomEventsAround).not.toHaveBeenCalled();
    store.dispose();
  });

  it('reports a successful jump after loading a room window around the target', async () => {
    const fake = new FakeQueryClient();
    const timeline = fakeTimelineAPI({
      getRoomEventsAround: vi.fn(async () => ({
        events: [
          threadMessageEvent('m1') as never,
          threadMessageEvent('m2') as never,
          threadMessageEvent('m3') as never
        ],
        startCursor: 'tl:start',
        endCursor: 'tl:end',
        hasOlder: true,
        hasNewer: true
      }))
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();
    const jumped = await store.jumpToMessage('m2');

    expect(jumped).toEqual({ status: 'loaded', hasNewer: true, hasOlder: true });
    expect(timeline.getRoomEventsAround).toHaveBeenCalledWith({
      roomId: 'room-1',
      eventId: 'm2',
      limit: 50
    });
    expect(store.rootEvents.map((event) => event.id)).toEqual(['m1', 'm2', 'm3']);
    expect(store.isInitialLoading).toBe(false);
    store.dispose();
  });

  it('keeps a retained latest room window across route boundaries', async () => {
    const getRoomEvents = vi
      .fn<RoomTimelineAPI['getRoomEvents']>()
      .mockResolvedValue(pageFromEvent(threadMessageEvent('latest-message')));
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      fakeTimelineAPI({ getRoomEvents })
    );

    await settle();
    await expect(store.restoreLatestWindow()).resolves.toBe(false);

    expect(getRoomEvents).toHaveBeenCalledOnce();
    expect(store.rootEvents.map((event) => event.id)).toEqual(['latest-message']);
    expect(store.isInitialLoading).toBe(false);
    store.dispose();
  });

  it('keeps the initial latest read alive across a route boundary', async () => {
    type RoomPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEvents']>>;
    const initial = deferred<RoomPage>();
    const getRoomEvents = vi
      .fn<RoomTimelineAPI['getRoomEvents']>()
      .mockImplementation(() => initial.promise);
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      fakeTimelineAPI({ getRoomEvents })
    );

    await expect(store.restoreLatestWindow()).resolves.toBe(false);
    initial.resolve(pageFromEvent(threadMessageEvent('loaded-after-boundary')));
    await settle();

    expect(getRoomEvents).toHaveBeenCalledOnce();
    expect(store.rootEvents.map((event) => event.id)).toEqual(['loaded-after-boundary']);
    expect(store.isInitialLoading).toBe(false);
    store.dispose();
  });

  it('retries a failed initial latest read at the next route boundary', async () => {
    const getRoomEvents = vi
      .fn<RoomTimelineAPI['getRoomEvents']>()
      .mockRejectedValueOnce(new Error('network failed'))
      .mockResolvedValueOnce(pageFromEvent(threadMessageEvent('retried-latest')));
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      fakeTimelineAPI({ getRoomEvents })
    );
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => undefined);

    await settle();
    await expect(store.restoreLatestWindow()).resolves.toBe(true);

    expect(getRoomEvents).toHaveBeenCalledTimes(2);
    expect(store.rootEvents.map((event) => event.id)).toEqual(['retried-latest']);
    expect(store.isInitialLoading).toBe(false);
    expect(consoleError).toHaveBeenCalledOnce();
    consoleError.mockRestore();
    store.dispose();
  });

  it('keeps a newer latest read active when an older read settles', async () => {
    type RoomPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEvents']>>;
    const initial = deferred<RoomPage>();
    const replacement = deferred<RoomPage>();
    const getRoomEvents = vi
      .fn<RoomTimelineAPI['getRoomEvents']>()
      .mockImplementationOnce(() => initial.promise)
      .mockImplementationOnce(() => replacement.promise);
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      fakeTimelineAPI({ getRoomEvents })
    );

    const replacing = store.jumpToLatest();
    initial.resolve(pageFromEvent(threadMessageEvent('stale-latest')));
    await settle();

    await expect(store.restoreLatestWindow()).resolves.toBe(false);
    expect(getRoomEvents).toHaveBeenCalledTimes(2);

    replacement.resolve(pageFromEvent(threadMessageEvent('current-latest')));
    await expect(replacing).resolves.toBe(true);
    await expect(store.restoreLatestWindow()).resolves.toBe(false);
    expect(getRoomEvents).toHaveBeenCalledTimes(2);
    expect(store.rootEvents.map((event) => event.id)).toEqual(['current-latest']);
    store.dispose();
  });

  it('restores the latest window after leaving a completed historical jump', async () => {
    const getRoomEvents = vi
      .fn<RoomTimelineAPI['getRoomEvents']>()
      .mockResolvedValueOnce(pageFromEvent(threadMessageEvent('initial-latest')))
      .mockResolvedValueOnce(pageFromEvent(threadMessageEvent('restored-latest')));
    const timeline = fakeTimelineAPI({
      getRoomEvents,
      getRoomEventsAround: vi.fn(async () => ({
        events: [threadMessageEvent('historical-target') as never],
        startCursor: 'tl:historical',
        endCursor: 'tl:historical',
        hasOlder: true,
        hasNewer: true
      }))
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );

    await settle();
    await store.jumpToMessage('historical-target');
    store.cancelPendingHistoricalJump();
    expect(getRoomEvents).toHaveBeenCalledOnce();
    expect(store.rootEvents.map((event) => event.id)).toEqual(['historical-target']);
    await expect(store.restoreLatestWindow()).resolves.toBe(true);

    expect(getRoomEvents).toHaveBeenCalledTimes(2);
    expect(store.rootEvents.map((event) => event.id)).toEqual(['restored-latest']);
    store.dispose();
  });

  it('retries a failed historical-window restoration at the next route boundary', async () => {
    const getRoomEvents = vi
      .fn<RoomTimelineAPI['getRoomEvents']>()
      .mockResolvedValueOnce(pageFromEvent(threadMessageEvent('initial-latest')))
      .mockRejectedValueOnce(new Error('network failed'))
      .mockResolvedValueOnce(pageFromEvent(threadMessageEvent('restored-latest')));
    const timeline = fakeTimelineAPI({
      getRoomEvents,
      getRoomEventsAround: vi.fn(async () => ({
        events: [threadMessageEvent('historical-target') as never],
        startCursor: 'tl:historical',
        endCursor: 'tl:historical',
        hasOlder: true,
        hasNewer: true
      }))
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => undefined);

    await settle();
    await store.jumpToMessage('historical-target');
    await expect(store.restoreLatestWindow()).resolves.toBe(false);
    await expect(store.restoreLatestWindow()).resolves.toBe(true);

    expect(getRoomEvents).toHaveBeenCalledTimes(3);
    expect(store.rootEvents.map((event) => event.id)).toEqual(['restored-latest']);
    expect(consoleError).toHaveBeenCalledOnce();
    consoleError.mockRestore();
    store.dispose();
  });

  it('cancels a pending historical jump without restarting the latest read', async () => {
    type AroundPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEventsAround']>>;
    const around = deferred<AroundPage>();
    const getRoomEvents = vi
      .fn<RoomTimelineAPI['getRoomEvents']>()
      .mockResolvedValue(pageFromEvent(threadMessageEvent('latest-message')));
    const timeline = fakeTimelineAPI({
      getRoomEvents,
      getRoomEventsAround: vi.fn(() => around.promise)
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();

    const jumping = store.jumpToMessage('historical-target');
    store.cancelPendingHistoricalJump();
    around.resolve({
      events: [threadMessageEvent('historical-target') as never],
      startCursor: 'tl:historical',
      endCursor: 'tl:historical',
      hasOlder: true,
      hasNewer: true
    });

    await expect(jumping).resolves.toMatchObject(notShown);
    expect(getRoomEvents).toHaveBeenCalledOnce();
    expect(store.rootEvents.map((event) => event.id)).toEqual(['latest-message']);
    expect(store.isInitialLoading).toBe(false);
    store.dispose();
  });

  it('keeps an in-flight message jump when lazy latest-page hydration arrives', async () => {
    const fake = new FakeQueryClient();
    type AroundPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEventsAround']>>;
    let resolveAround: ((value: AroundPage) => void) | undefined;
    const aroundPage = new Promise<AroundPage>((resolve) => {
      resolveAround = resolve;
    });
    const timeline = fakeTimelineAPI({ getRoomEventsAround: vi.fn(() => aroundPage) });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    const jumping = store.jumpToMessage('historical-target');
    await hydrateRoomPage(store, timeline, new RoomTimelinePage());
    expect(store.isInitialLoading).toBe(true);
    resolveAround?.({
      events: [threadMessageEvent('historical-target') as never],
      startCursor: 'tl:historical',
      endCursor: 'tl:historical',
      hasOlder: true,
      hasNewer: true
    });

    await expect(jumping).resolves.toEqual({ status: 'loaded', hasNewer: true, hasOlder: true });
    expect(store.rootEvents.map((event) => event.id)).toEqual(['historical-target']);
    store.dispose();
  });

  it('cancels an in-flight historical jump at a room lifecycle boundary', async () => {
    const fake = new FakeQueryClient();
    type AroundPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEventsAround']>>;
    let resolveAround: ((value: AroundPage) => void) | undefined;
    const aroundPage = new Promise<AroundPage>((resolve) => {
      resolveAround = resolve;
    });
    const timeline = fakeTimelineAPI({ getRoomEventsAround: vi.fn(() => aroundPage) });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await hydrateRoomPage(store, timeline, projectedMessagePage('latest-message'));
    const jumping = store.jumpToMessage('historical-target');
    await store.restoreLatestWindow();
    resolveAround?.({
      events: [threadMessageEvent('historical-target') as never],
      startCursor: 'tl:historical',
      endCursor: 'tl:historical',
      hasOlder: true,
      hasNewer: true
    });

    await expect(jumping).resolves.toMatchObject(notShown);
    expect(store.rootEvents.map((event) => event.id)).toEqual(['latest-message']);
    store.dispose();
  });

  it('scrubs an open thread, rejects its in-flight plaintext, and reloads only after access returns', async () => {
    type ThreadPage = Awaited<ReturnType<RoomTimelineAPI['getThreadEvents']>>;
    let resolveRevokedRead: ((value: ThreadPage) => void) | undefined;
    const revokedRead = new Promise<ThreadPage>((resolve) => {
      resolveRevokedRead = resolve;
    });
    const getThreadEvents = vi
      .fn<RoomTimelineAPI['getThreadEvents']>()
      .mockImplementationOnce(() => revokedRead)
      .mockResolvedValueOnce({
        events: [threadMessageEvent('restored-thread-message', 'thread-root') as never],
        startCursor: 'thread:restored',
        endCursor: 'thread:restored',
        hasOlder: false,
        hasNewer: false
      });
    const timeline = fakeTimelineAPI({ getThreadEvents });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 'thread-root' },
      timeline
    );

    store.events = [threadMessageEvent('cached-thread-plaintext', 'thread-root') as never];
    store.clearForAccessRevocation();
    expect(store.events).toEqual([]);
    expect(store.isInitialLoading).toBe(false);
    expect(getThreadEvents).toHaveBeenCalledTimes(1);

    resolveRevokedRead?.({
      events: [threadMessageEvent('late-revoked-plaintext', 'thread-root') as never],
      startCursor: 'thread:revoked',
      endCursor: 'thread:revoked',
      hasOlder: false,
      hasNewer: false
    });
    await settle();
    expect(store.events).toEqual([]);
    expect(getThreadEvents).toHaveBeenCalledTimes(1);

    store.restoreAfterAccessGrant();
    await settle();
    expect(getThreadEvents).toHaveBeenCalledTimes(2);
    expect(store.events.map(({ id }) => id)).toEqual(['restored-thread-message']);
    expect(store.isInitialLoading).toBe(false);
    store.dispose();
  });

  it('keeps the revocation fence closed across late projection and command rows', async () => {
    const timeline = fakeTimelineAPI();
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await hydrateRoomPage(store, timeline, projectedMessagePage('secret'));
    const late = deferred<EventConnectionPage>();
    vi.mocked(timeline.getRoomEvents).mockReturnValueOnce(late.promise);
    const pending = store.hydrateRealtimeProjection('old-cursor', () => true);
    store.clearForAccessRevocation();
    late.resolve(roomTimelinePageToEventConnectionPage(projectedMessagePage('late-projection')));
    await pending;
    store.ingestEvent(threadMessageEvent('late-command') as never);
    expect(store.events).toEqual([]);
    expect(store.ensureEvent('late-preview')).toBeUndefined();

    store.restoreAfterAccessGrant();
    await hydrateRoomPage(store, timeline, projectedMessagePage('authorised-again'));
    expect(store.rootEvents.map((event) => event.id)).toEqual(['authorised-again']);
    store.dispose();
  });

  it('rejects delayed room pagination after a projection reset', async () => {
    type RoomPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEvents']>>;
    const older = deferred<RoomPage>();
    const current = projectedMessagePage('current');
    current.startCursor = 'before-current';
    current.hasOlder = true;
    const timeline = fakeTimelineAPI({
      getRoomEvents: vi
        .fn<RoomTimelineAPI['getRoomEvents']>()
        .mockResolvedValueOnce(roomTimelinePageToEventConnectionPage(current))
        .mockImplementationOnce(() => older.promise)
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();

    const loading = store.loadMore();
    store.resetProjectionState();
    older.resolve({
      events: [threadMessageEvent('stale-older') as never],
      startCursor: 'before-stale',
      endCursor: 'stale',
      hasOlder: false,
      hasNewer: true
    });
    await loading;

    expect(store.events).toEqual([]);
    expect(store.isLoadingMore).toBe(false);
    store.dispose();
  });

  it('reloads a mounted room timeline after a projection reset', async () => {
    const getRoomEvents = vi
      .fn<RoomTimelineAPI['getRoomEvents']>()
      .mockResolvedValueOnce(pageFromEvent(threadMessageEvent('before-reset')))
      .mockResolvedValueOnce(pageFromEvent(threadMessageEvent('after-reset')));
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      fakeTimelineAPI({ getRoomEvents })
    );
    await settle();

    store.resetProjectionState();
    await store.hydrateRealtimeProjection('opaque-reset-cursor', () => true);
    await settle();

    expect(store.rootEvents.map((event) => event.id)).toEqual(['after-reset']);
    expect(getRoomEvents).toHaveBeenCalledTimes(2);
    store.dispose();
  });

  it.each([false, true])(
    'shows the latest window during an anchored recovery read (with a post: %s)',
    async (withPost) => {
      const around = deferred<EventConnectionPage>();
      const latest = {
        ...pageFromEvent(threadMessageEvent('latest')),
        hasOlder: false,
        hasNewer: false
      };
      const store = new MessagesStore(
        new FakeQueryClient() as unknown as ServerConnection,
        () => null,
        { roomId: 'room-1' },
        fakeTimelineAPI({
          getRoomEvents: vi.fn(async () => latest),
          getRoomEventsAround: vi.fn(() => around.promise)
        })
      );
      await settle();
      store.setAnchor('latest');
      store.resetProjectionState();
      const hydrating = store.hydrateRealtimeProjection('cursor', () => true);

      // The host clears its position before it asks for the latest window.
      store.clearAnchor();
      store.showLatest();
      if (withPost) store.ingestEvent(threadMessageEvent('posted'));
      around.resolve({ ...pageFromEvent(threadMessageEvent('old')), hasNewer: true });
      await hydrating;
      await vi.waitFor(() => expect(store.isCurrent).toBe(true));

      expect(store.rootEvents.map((event) => event.id)).toEqual(
        withPost ? ['latest', 'posted'] : ['latest']
      );
      store.dispose();
    }
  );

  it('keeps a pending latest read and cancels a jump when it shows the latest window', async () => {
    const latest = deferred<EventConnectionPage>();
    const around = deferred<EventConnectionPage>();
    const getRoomEvents = vi.fn(() => latest.promise);
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      fakeTimelineAPI({ getRoomEvents, getRoomEventsAround: vi.fn(() => around.promise) })
    );
    const jumping = store.jumpToMessage('old');
    store.showLatest();
    around.resolve({ ...pageFromEvent(threadMessageEvent('old')), hasNewer: true });
    expect(await jumping).toEqual({ status: 'superseded' });
    latest.resolve({ ...pageFromEvent(threadMessageEvent('latest')), hasOlder: false });
    await vi.waitFor(() => expect(store.isCurrent).toBe(true));
    expect(store.rootEvents.map((event) => event.id)).toEqual(['latest']);
    expect(getRoomEvents).toHaveBeenCalledOnce();
    store.dispose();
  });

  it('stops loading the author of a message that a shared read reports as missing', async () => {
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      fakeTimelineAPI()
    );
    await settle();
    store.ingestEvent({ ...threadMessageEvent('m1'), actorResolution: 'loading' });
    store.captureMessageReconciliation(new Set(['m1']))('m1', null, true);
    expect(store.events[0]?.actorResolution).toBeUndefined();
    expect(store.events[0]?.event).toMatchObject({ body: null });
    store.dispose();
  });

  it('treats a discarded permission-reset response as a retryable read', async () => {
    const getRoomEvents = vi
      .fn<RoomTimelineAPI['getRoomEvents']>()
      .mockRejectedValueOnce(new StaleResponseError(false))
      .mockResolvedValueOnce(pageFromEvent(threadMessageEvent('after-reset')));
    const errorLog = vi.spyOn(console, 'error').mockImplementation(() => {});
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      fakeTimelineAPI({ getRoomEvents })
    );
    try {
      await vi.waitFor(() => expect(store.isInitialLoading).toBe(false));
      expect(errorLog).not.toHaveBeenCalled();

      await store.hydrateRealtimeProjection('replacement-cursor', () => true);
      expect(store.rootEvents.map((event) => event.id)).toEqual(['after-reset']);
    } finally {
      store.dispose();
      errorLog.mockRestore();
    }
  });

  it('keeps a warm timeline visible until its replacement window arrives', async () => {
    type RoomPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEvents']>>;
    const replacement = deferred<RoomPage>();
    const getRoomEvents = vi
      .fn<RoomTimelineAPI['getRoomEvents']>()
      .mockResolvedValueOnce(pageFromEvent(threadMessageEvent('old-row')))
      .mockImplementationOnce(() => replacement.promise);
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      fakeTimelineAPI({ getRoomEvents })
    );
    await settle();

    const hydration = store.hydrateRealtimeProjection('replacement-cursor', () => true, true);
    expect(store.isInitialLoading).toBe(false);
    expect(store.rootEvents.map((event) => event.id)).toEqual(['old-row']);

    replacement.resolve(pageFromEvent(threadMessageEvent('new-row')));
    await hydration;
    expect(store.rootEvents.map((event) => event.id)).toEqual(['new-row']);
    store.dispose();
  });

  it('purges plaintext but restores a fresh window around the viewport after a reset', async () => {
    const getRoomEventsAround = vi
      .fn<RoomTimelineAPI['getRoomEventsAround']>()
      .mockResolvedValue({ ...pageFromEvent(threadMessageEvent('anchor')), hasNewer: true });
    const timeline = fakeTimelineAPI({ getRoomEventsAround });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await hydrateRoomPage(store, timeline, projectedMessagePage('old-private-row'));
    store.setAnchor('anchor');
    store.resetProjectionState();
    expect(store.events).toEqual([]);
    expect(store.recoveryAnchor).toEqual({ eventId: 'anchor' });
    store.resetProjectionState();
    await store.hydrateRealtimeProjection('fresh-boundary', () => true);
    expect(getRoomEventsAround).toHaveBeenCalledWith(
      expect.objectContaining({
        roomId: 'room-1',
        eventId: 'anchor',
        minimumCursor: 'fresh-boundary'
      })
    );
    expect(store.events.map((event) => event.id)).toEqual(['anchor']);
    expect(store.recoveryAnchor?.hasNewer).toBe(true);
    store.clearForAccessRevocation();
    expect(store.recoveryAnchor).toBeNull();
    expect(store.events).toEqual([]);
    store.dispose();
  });

  it('falls back to a fresh latest window when the saved viewport event no longer exists', async () => {
    const getRoomEvents = vi
      .fn<RoomTimelineAPI['getRoomEvents']>()
      .mockResolvedValue(pageFromEvent(threadMessageEvent('fresh')));
    const timeline = fakeTimelineAPI({
      getRoomEvents,
      getRoomEventsAround: vi.fn().mockRejectedValue(new ConnectError('gone', Code.NotFound))
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await hydrateRoomPage(store, timeline, projectedMessagePage('old-private-row'));
    store.setAnchor('gone');
    store.resetProjectionState();
    await store.hydrateRealtimeProjection('fresh-boundary', () => true);
    expect(store.events.map((event) => event.id)).toEqual(['fresh']);
    expect(getRoomEvents).toHaveBeenCalledWith(
      expect.objectContaining({ minimumCursor: 'fresh-boundary' })
    );
    store.dispose();
  });

  it('discards the saved position when fresh timeline access is denied', async () => {
    const timeline = fakeTimelineAPI({
      getRoomEventsAround: vi
        .fn()
        .mockRejectedValue(new ConnectError('denied', Code.PermissionDenied))
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await hydrateRoomPage(store, timeline, projectedMessagePage('private-row'));
    store.setAnchor('private-row');
    store.resetProjectionState();
    expect(await store.hydrateRealtimeProjection('fresh-boundary', () => true)).toBe(false);
    expect(store.events).toEqual([]);
    expect(store.recoveryAnchor).toBeNull();
    store.dispose();
  });

  it('pages a restored thread forward and can return to its latest window', async () => {
    const getThreadEvents = vi
      .fn<RoomTimelineAPI['getThreadEvents']>()
      .mockResolvedValueOnce(pageFromEvent(threadMessageEvent('root')))
      .mockResolvedValueOnce(pageFromEvent(threadMessageEvent('new-reply', 'root')))
      .mockResolvedValueOnce(pageFromEvent(threadMessageEvent('latest-reply', 'root')));
    const getThreadEventsAround = vi
      .fn<RoomTimelineAPI['getThreadEventsAround']>()
      .mockResolvedValue({
        ...pageFromEvent(threadMessageEvent('anchor', 'root')),
        endCursor: 'after-anchor',
        hasNewer: true
      });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 'root' },
      fakeTimelineAPI({ getThreadEvents, getThreadEventsAround })
    );
    await settle();
    store.setAnchor('anchor');
    store.resetProjectionState();
    await store.hydrateRealtimeProjection('fresh-boundary', () => true);
    expect(getThreadEventsAround).toHaveBeenCalledWith(
      expect.objectContaining({
        threadRootEventId: 'root',
        eventId: 'anchor',
        minimumCursor: 'fresh-boundary'
      })
    );
    const newer = await store.loadNewer();
    expect(getThreadEvents).toHaveBeenLastCalledWith(
      expect.objectContaining({ after: 'after-anchor', threadRootEventId: 'root' })
    );
    expect(store.threadEvents.map((event) => event.id)).toContain('new-reply');
    expect(newer).toEqual({ status: 'loaded', hasNewer: false });
    await store.jumpToLatest();
    expect(store.threadEvents.map((event) => event.id)).toEqual(['latest-reply']);
    store.dispose();
  });

  it('refreshes the reloaded window after a projection reset', async () => {
    type RoomPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEvents']>>;
    const resetRead = deferred<RoomPage>();
    const getRoomEvents = vi
      .fn<RoomTimelineAPI['getRoomEvents']>()
      .mockResolvedValueOnce(pageFromEvent(threadMessageEvent('before-reset')))
      .mockImplementationOnce(() => resetRead.promise)
      .mockResolvedValueOnce(pageFromEvent(threadMessageEvent('replacement')));
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      fakeTimelineAPI({ getRoomEvents })
    );
    await settle();

    store.resetProjectionState();
    const hydration = store.hydrateRealtimeProjection('opaque-reset-cursor', () => true);
    // The refresh waits for the reload instead of superseding it.
    const refresh = store.refreshCurrentWindow();
    await settle();
    expect(store.isInitialLoading).toBe(true);
    expect(getRoomEvents).toHaveBeenCalledTimes(2);

    resetRead.resolve(pageFromEvent(threadMessageEvent('reloaded')));
    await expect(hydration).resolves.toBe(true);
    await refresh;
    expect(store.isInitialLoading).toBe(false);
    // A room refresh merges its latest page into the reloaded window.
    expect(store.rootEvents.map((event) => event.id).sort()).toEqual(['reloaded', 'replacement']);
    store.dispose();
  });

  it('rejects delayed thread pagination after access revocation', async () => {
    type ThreadPage = Awaited<ReturnType<RoomTimelineAPI['getThreadEvents']>>;
    const older = deferred<ThreadPage>();
    const getThreadEvents = vi
      .fn<RoomTimelineAPI['getThreadEvents']>()
      .mockResolvedValueOnce({
        events: [threadMessageEvent('thread-root') as never],
        startCursor: 'before-thread',
        endCursor: 'thread',
        hasOlder: true,
        hasNewer: false
      })
      .mockImplementationOnce(() => older.promise);
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 'thread-root' },
      fakeTimelineAPI({ getThreadEvents })
    );
    await settle();

    const loading = store.loadMore();
    store.clearForAccessRevocation();
    older.resolve({
      events: [threadMessageEvent('stale-reply', 'thread-root') as never],
      startCursor: 'before-stale',
      endCursor: 'stale',
      hasOlder: false,
      hasNewer: true
    });
    await loading;

    expect(store.events).toEqual([]);
    expect(store.isLoadingMore).toBe(false);
    store.dispose();
  });

  it('keeps the late latest-page fallback when an in-flight jump omits its target', async () => {
    const fake = new FakeQueryClient();
    type AroundPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEventsAround']>>;
    let resolveAround: ((value: AroundPage) => void) | undefined;
    const aroundPage = new Promise<AroundPage>((resolve) => {
      resolveAround = resolve;
    });
    const timeline = fakeTimelineAPI({ getRoomEventsAround: vi.fn(() => aroundPage) });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    const jumping = store.jumpToMessage('missing-target');
    await hydrateRoomPage(store, timeline, projectedMessagePage('latest-message'));
    resolveAround?.({
      events: [threadMessageEvent('other-message') as never],
      startCursor: null,
      endCursor: null,
      hasOlder: false,
      hasNewer: false
    });

    await expect(jumping).resolves.toMatchObject(notShown);
    expect(store.rootEvents.map((event) => event.id)).toEqual(['latest-message']);
    expect(store.isInitialLoading).toBe(false);
    store.dispose();
  });

  it('keeps the late latest-page fallback when an in-flight jump fails', async () => {
    const fake = new FakeQueryClient();
    let rejectAround: ((reason: Error) => void) | undefined;
    const aroundPage = new Promise<never>((_resolve, reject) => {
      rejectAround = reject;
    });
    const timeline = fakeTimelineAPI({ getRoomEventsAround: vi.fn(() => aroundPage) });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    const jumping = store.jumpToMessage('failed-target');
    await hydrateRoomPage(store, timeline, projectedMessagePage('latest-message'));
    rejectAround?.(new Error('network failed'));

    await expect(jumping).resolves.toMatchObject(notShown);
    expect(store.rootEvents.map((event) => event.id)).toEqual(['latest-message']);
    expect(store.isInitialLoading).toBe(false);
    store.dispose();
  });

  it('completes a jump when late hydration contains a target omitted by the around page', async () => {
    const fake = new FakeQueryClient();
    type AroundPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEventsAround']>>;
    let resolveAround: ((value: AroundPage) => void) | undefined;
    const aroundPage = new Promise<AroundPage>((resolve) => {
      resolveAround = resolve;
    });
    const timeline = fakeTimelineAPI({ getRoomEventsAround: vi.fn(() => aroundPage) });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    const jumping = store.jumpToMessage('hydrated-target');
    await hydrateRoomPage(store, timeline, projectedMessagePage('hydrated-target'));
    resolveAround?.({
      events: [threadMessageEvent('other-message') as never],
      startCursor: null,
      endCursor: null,
      hasOlder: false,
      hasNewer: false
    });

    await expect(jumping).resolves.toMatchObject(shown);
    expect(store.rootEvents.map((event) => event.id)).toEqual(['hydrated-target']);
    store.dispose();
  });

  it('completes a jump when late hydration contains the target after the around read fails', async () => {
    const fake = new FakeQueryClient();
    let rejectAround: ((reason: Error) => void) | undefined;
    const aroundPage = new Promise<never>((_resolve, reject) => {
      rejectAround = reject;
    });
    const timeline = fakeTimelineAPI({ getRoomEventsAround: vi.fn(() => aroundPage) });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    const jumping = store.jumpToMessage('hydrated-target');
    await hydrateRoomPage(store, timeline, projectedMessagePage('hydrated-target'));
    rejectAround?.(new Error('network failed'));

    await expect(jumping).resolves.toMatchObject(shown);
    expect(store.rootEvents.map((event) => event.id)).toEqual(['hydrated-target']);
    store.dispose();
  });

  it('reports a failed jump when the around page omits the target', async () => {
    const fake = new FakeQueryClient();
    const timeline = fakeTimelineAPI({
      getRoomEventsAround: vi.fn(async () => ({
        events: [threadMessageEvent('m3') as never],
        startCursor: 'tl:start',
        endCursor: 'tl:end',
        hasOlder: false,
        hasNewer: false
      }))
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();
    store.events = [threadMessageEvent('m1') as never];
    const jumped = await store.jumpToMessage('m2');

    expect(jumped).toMatchObject(notShown);
    expect(store.rootEvents.map((event) => event.id)).toEqual(['m1']);
    expect(store.isInitialLoading).toBe(false);
    store.dispose();
  });

  it('reports a failed jump when loading the target window rejects', async () => {
    const fake = new FakeQueryClient();
    const timeline = fakeTimelineAPI({
      getRoomEventsAround: vi.fn(async () => {
        throw new Error('network failed');
      })
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();
    const jumped = await store.jumpToMessage('m2');

    expect(jumped).toMatchObject(notShown);
    expect(store.isInitialLoading).toBe(false);
    store.dispose();
  });

  it('discards a jump response superseded by a newer jump', async () => {
    const fake = new FakeQueryClient();
    type AroundPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEventsAround']>>;
    let resolveFirst: ((value: AroundPage) => void) | undefined;
    const firstPage = new Promise<AroundPage>((resolve) => {
      resolveFirst = resolve;
    });
    const timeline = fakeTimelineAPI({
      getRoomEventsAround: vi
        .fn()
        .mockReturnValueOnce(firstPage)
        .mockResolvedValueOnce({
          events: [threadMessageEvent('new-target') as never],
          startCursor: 'tl:new',
          endCursor: 'tl:new',
          hasOlder: false,
          hasNewer: false
        })
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();
    const firstJump = store.jumpToMessage('old-target');
    const secondJump = store.jumpToMessage('new-target');
    await expect(secondJump).resolves.toMatchObject(shown);

    resolveFirst?.({
      events: [threadMessageEvent('old-target') as never],
      startCursor: 'tl:old',
      endCursor: 'tl:old',
      hasOlder: false,
      hasNewer: false
    });

    await expect(firstJump).resolves.toMatchObject(notShown);
    expect(store.rootEvents.map((event) => event.id)).toEqual(['new-target']);
    expect(store.isInitialLoading).toBe(false);
    store.dispose();
  });

  it('does not cancel the initial room load when jumping to an already-loaded event', async () => {
    const fake = new FakeQueryClient();
    type RoomPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEvents']>>;
    let resolveInitial: ((value: RoomPage) => void) | undefined;
    const initialPage = new Promise<RoomPage>((resolve) => {
      resolveInitial = resolve;
    });
    const timeline = fakeTimelineAPI({ getRoomEvents: vi.fn(() => initialPage) });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    store.events = [threadMessageEvent('linked-realtime') as never];
    await expect(store.jumpToMessage('linked-realtime')).resolves.toMatchObject(shown);
    expect(store.isInitialLoading).toBe(true);

    resolveInitial?.({
      events: [threadMessageEvent('authoritative') as never],
      startCursor: null,
      endCursor: null,
      hasOlder: false,
      hasNewer: false
    });
    await settle();

    expect(store.rootEvents.map((event) => event.id)).toEqual(['authoritative', 'linked-realtime']);
    expect(store.isInitialLoading).toBe(false);
    store.dispose();
  });

  it('discards load-newer results from a replaced jump window', async () => {
    const fake = new FakeQueryClient();
    type RoomPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEvents']>>;
    let resolveNewer: ((value: RoomPage) => void) | undefined;
    const newerPage = new Promise<RoomPage>((resolve) => {
      resolveNewer = resolve;
    });
    const timeline = fakeTimelineAPI({
      getRoomEvents: vi
        .fn()
        .mockResolvedValueOnce({
          events: [],
          startCursor: null,
          endCursor: null,
          hasOlder: false,
          hasNewer: false
        })
        .mockReturnValueOnce(newerPage),
      getRoomEventsAround: vi
        .fn()
        .mockResolvedValueOnce({
          events: [threadMessageEvent('first-target') as never],
          startCursor: 'tl:first',
          endCursor: 'tl:first',
          hasOlder: true,
          hasNewer: true
        })
        .mockResolvedValueOnce({
          events: [threadMessageEvent('second-target') as never],
          startCursor: 'tl:second',
          endCursor: 'tl:second',
          hasOlder: true,
          hasNewer: true
        })
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();
    await store.jumpToMessage('first-target');
    const loadingNewer = store.loadNewer();
    await store.jumpToMessage('second-target');

    resolveNewer?.({
      events: [threadMessageEvent('stale-newer') as never],
      startCursor: 'tl:stale',
      endCursor: 'tl:stale',
      hasOlder: false,
      hasNewer: false
    });
    await expect(loadingNewer).resolves.toEqual({ status: 'superseded' });

    expect(store.rootEvents.map((event) => event.id)).toEqual(['second-target']);
    store.dispose();
  });

  it('discards load-newer results after a room lifecycle restoration', async () => {
    const fake = new FakeQueryClient();
    type RoomPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEvents']>>;
    let resolveNewer!: (value: RoomPage) => void;
    const timeline = fakeTimelineAPI({
      getRoomEvents: vi.fn(
        () =>
          new Promise<RoomPage>((resolve) => {
            resolveNewer = resolve;
          })
      ),
      getRoomEventsAround: vi.fn(async () => ({
        events: [threadMessageEvent('historical-target') as never],
        startCursor: 'tl:historical',
        endCursor: 'tl:historical',
        hasOlder: true,
        hasNewer: true
      }))
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await hydrateRoomPage(store, timeline, projectedMessagePage('latest-message'));
    await store.jumpToMessage('historical-target');
    const loadingNewer = store.loadNewer();
    vi.mocked(timeline.getRoomEvents).mockResolvedValueOnce(
      roomTimelinePageToEventConnectionPage(projectedMessagePage('latest-message'))
    );
    await store.restoreLatestWindow();
    resolveNewer({
      events: [threadMessageEvent('stale-newer') as never],
      startCursor: 'tl:stale',
      endCursor: 'tl:stale',
      hasOlder: false,
      hasNewer: false
    });
    await loadingNewer;

    expect(store.rootEvents.map((event) => event.id)).toEqual(['latest-message']);
    store.dispose();
  });

  it('discards an in-flight jump after returning to the present', async () => {
    const fake = new FakeQueryClient();
    type AroundPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEventsAround']>>;
    let resolveAround: ((value: AroundPage) => void) | undefined;
    const aroundPage = new Promise<AroundPage>((resolve) => {
      resolveAround = resolve;
    });
    const timeline = fakeTimelineAPI({
      getRoomEvents: vi
        .fn()
        .mockResolvedValueOnce({
          events: [],
          startCursor: null,
          endCursor: null,
          hasOlder: false,
          hasNewer: false
        })
        .mockResolvedValueOnce({
          events: [threadMessageEvent('present') as never],
          startCursor: 'tl:present',
          endCursor: 'tl:present',
          hasOlder: false,
          hasNewer: false
        }),
      getRoomEventsAround: vi.fn(() => aroundPage)
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();
    const jumping = store.jumpToMessage('historical');
    const returningToPresent = store.jumpToLatest();
    await settle();
    await expect(returningToPresent).resolves.toBe(true);

    resolveAround?.({
      events: [threadMessageEvent('historical') as never],
      startCursor: 'tl:historical',
      endCursor: 'tl:historical',
      hasOlder: true,
      hasNewer: true
    });

    await expect(jumping).resolves.toMatchObject(notShown);
    expect(store.rootEvents.map((event) => event.id)).toEqual(['present']);
    store.dispose();
  });

  it('resolves returning to present only after initial backfill completes', async () => {
    const fake = new FakeQueryClient();
    type RoomPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEvents']>>;
    let resolveOlder: ((page: RoomPage) => void) | undefined;
    const olderPage = new Promise<RoomPage>((resolve) => {
      resolveOlder = resolve;
    });
    const timeline = fakeTimelineAPI({
      getRoomEvents: vi
        .fn()
        .mockResolvedValueOnce(emptyPage())
        .mockResolvedValueOnce({
          events: [threadMessageEvent('present') as never],
          startCursor: 'tl:present',
          endCursor: 'tl:present',
          hasOlder: true,
          hasNewer: false
        })
        .mockImplementationOnce(() => olderPage)
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();

    let completed = false;
    const returningToPresent = store.jumpToLatest().then((loaded) => {
      completed = true;
      return loaded;
    });
    await settle();
    expect(completed).toBe(false);

    resolveOlder?.({
      events: [threadMessageEvent('older') as never],
      startCursor: 'tl:older',
      endCursor: 'tl:older',
      hasOlder: false,
      hasNewer: true
    });

    await expect(returningToPresent).resolves.toBe(true);
    expect(store.rootEvents.map((event) => event.id)).toEqual(['older', 'present']);
    store.dispose();
  });

  it('clears jump loading when an in-flight jump is superseded by a loaded target', async () => {
    const fake = new FakeQueryClient();
    type AroundPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEventsAround']>>;
    const unresolvedAround = new Promise<AroundPage>(() => {});
    const timeline = fakeTimelineAPI({ getRoomEventsAround: vi.fn(() => unresolvedAround) });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();
    store.events = [threadMessageEvent('loaded-target') as never];
    void store.jumpToMessage('missing-target');
    expect(store.isInitialLoading).toBe(true);

    await expect(store.jumpToMessage('loaded-target')).resolves.toMatchObject(shown);
    expect(store.isInitialLoading).toBe(false);
    store.dispose();
  });

  it('keeps initial-load ownership while a refresh waits for the first read', async () => {
    const fake = new FakeQueryClient();
    type RoomPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEvents']>>;
    const initial = deferred<RoomPage>();
    const timeline = fakeTimelineAPI({
      getRoomEvents: vi
        .fn()
        .mockReturnValueOnce(initial.promise)
        .mockResolvedValueOnce({
          events: [threadMessageEvent('refreshed') as never],
          startCursor: 'tl:refreshed',
          endCursor: 'tl:refreshed',
          hasOlder: false,
          hasNewer: false
        })
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    expect(store.isInitialLoading).toBe(true);

    const refresh = store.refreshCurrentWindow();
    await settle();
    expect(store.isInitialLoading).toBe(true);
    expect(store.isCurrent).toBe(false);

    initial.resolve(pageFromEvent(threadMessageEvent('initial')));
    await refresh;
    expect(store.rootEvents.map((event) => event.id).sort()).toEqual(['initial', 'refreshed']);
    expect(store.isInitialLoading).toBe(false);
    expect(store.isCurrent).toBe(true);
    store.dispose();
  });

  it('loads room history through the injected timeline API', async () => {
    const fake = new FakeQueryClient();
    const timeline = fakeTimelineAPI({
      getRoomEvents: vi.fn(async () => ({
        events: [threadMessageEvent('m1') as never],
        startCursor: 'tl:cursor-1',
        endCursor: 'tl:cursor-1',
        hasOlder: false,
        hasNewer: false
      }))
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );

    await settle();

    expect(timeline.getRoomEvents).toHaveBeenCalledWith({ roomId: 'room-1', limit: 50 });
    expect(fake.queryMock).not.toHaveBeenCalled();
    expect(store.rootEvents.map((event) => event.id)).toEqual(['m1']);
    store.dispose();
  });

  it('backfills the initial room window when the latest page has too few messages', async () => {
    const join = roomSystemEvent('join-1', TimelineEventKind.UserJoinedRoom);
    const firstMessage = threadMessageEvent('m2');
    const olderMessage = threadMessageEvent('m1');
    const fake = new FakeQueryClient();
    const timeline = fakeTimelineAPI({
      getRoomEvents: vi
        .fn()
        .mockResolvedValueOnce({
          events: [firstMessage as never, join as never],
          startCursor: 'tl:cursor-join',
          endCursor: 'tl:cursor-join',
          hasOlder: true,
          hasNewer: false
        })
        .mockResolvedValueOnce({
          events: [olderMessage as never],
          startCursor: 'tl:cursor-message',
          endCursor: 'tl:cursor-message',
          hasOlder: false,
          hasNewer: true
        })
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );

    await vi.waitFor(() => {
      expect(store.isInitialLoading).toBe(false);
      expect(store.rootEvents.map((event) => event.id)).toEqual(['m1', 'join-1', 'm2']);
    });
    expect(timeline.getRoomEvents).toHaveBeenNthCalledWith(1, { roomId: 'room-1', limit: 50 });
    expect(timeline.getRoomEvents).toHaveBeenNthCalledWith(2, {
      roomId: 'room-1',
      limit: 50,
      before: 'tl:cursor-join'
    });
    store.dispose();
  });

  it('shows the loaded rows when a backfill page fails, and does not retry at once', async () => {
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {});
    const getRoomEvents = vi
      .fn<RoomTimelineAPI['getRoomEvents']>()
      .mockResolvedValueOnce({
        ...pageFromEvent(threadMessageEvent('m2')),
        startCursor: 'before-m2',
        hasOlder: true
      })
      // The success after the failures ends the loop if the store does retry.
      .mockRejectedValueOnce(new ConnectError('offline', Code.Internal))
      .mockResolvedValue(pageFromEvent(threadMessageEvent('m1')));
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      fakeTimelineAPI({ getRoomEvents })
    );
    await vi.waitFor(() => expect(store.isInitialLoading).toBe(false));

    expect(getRoomEvents).toHaveBeenCalledTimes(2);
    expect(store.rootEvents.map((event) => event.id)).toEqual(['m2']);
    expect(store.isCurrent).toBe(true);
    // The page can still be read later.
    await expect(store.loadMore()).resolves.toBe(true);
    expect(store.rootEvents.map((event) => event.id)).toEqual(['m1', 'm2']);
    store.dispose();
    consoleError.mockRestore();
  });

  /** A room store that a jump left on the historical window of `m10`. */
  async function historicalRoomStore(overrides: Partial<RoomTimelineAPI> = {}) {
    const latest = { ...pageFromEvent(threadMessageEvent('m90')), hasOlder: false };
    const getRoomEvents = vi.fn<RoomTimelineAPI['getRoomEvents']>().mockResolvedValue(latest);
    const getRoomEventsAround = vi.fn<RoomTimelineAPI['getRoomEventsAround']>().mockResolvedValue({
      ...pageFromEvent(threadMessageEvent('m10')),
      startCursor: 'before-m10',
      endCursor: 'after-m10',
      hasOlder: true,
      hasNewer: true
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      fakeTimelineAPI({ getRoomEvents, getRoomEventsAround, ...overrides })
    );
    await settle();
    await store.jumpToMessage('m10');
    expect(store.needsLatestWindow).toBe(true);
    return { store, getRoomEvents, getRoomEventsAround };
  }

  describe('older page during a refresh', () => {
    type Page = Awaited<ReturnType<RoomTimelineAPI['getRoomEvents']>>;
    const latest = (hasOlder = true): Page => ({
      ...pageFromEvent(threadMessageEvent('m90')),
      startCursor: 'before-m90',
      hasOlder
    });
    const older = () => pageFromEvent(threadMessageEvent('m1'));

    /** A store that reads an older page, and the control of each later read. */
    async function pagingStore() {
      const getRoomEvents = vi
        .fn<RoomTimelineAPI['getRoomEvents']>()
        .mockResolvedValueOnce(latest())
        // The start of the initial backfill.
        .mockRejectedValueOnce(new StaleResponseError(false));
      const store = new MessagesStore(
        new FakeQueryClient() as unknown as ServerConnection,
        () => null,
        { roomId: 'room-1' },
        fakeTimelineAPI({ getRoomEvents })
      );
      await settle();
      expect(store.isCurrent).toBe(true);
      getRoomEvents.mockClear();
      const reads: ReturnType<typeof deferred<Page>>[] = [];
      getRoomEvents.mockImplementation(() => {
        const read = deferred<Page>();
        reads.push(read);
        return read.promise;
      });
      return { store, getRoomEvents, reads, loading: store.loadMore() };
    }

    it.each(['response', 'failure'])(
      'reads the page again after the refresh superseded its %s',
      async (outcome) => {
        const { store, getRoomEvents, reads, loading } = await pagingStore();
        const refreshing = store.refreshCurrentWindow(null);
        if (outcome === 'response') reads[0]!.resolve(older());
        else reads[0]!.reject(new Error('superseded'));
        await settle();
        expect(reads).toHaveLength(2);
        expect(store.olderPageError).toBeNull();

        // Another refresh supersedes the first one. The page waits for both.
        const again = store.refreshCurrentWindow(null);
        reads[1]!.resolve(latest());
        await refreshing;
        await settle();
        expect(reads).toHaveLength(3);
        reads[2]!.resolve(latest());
        await again;
        await settle();
        expect(getRoomEvents).toHaveBeenCalledTimes(4);
        expect(getRoomEvents).toHaveBeenLastCalledWith(
          expect.objectContaining({ before: 'before-m90' })
        );
        reads[3]!.resolve(older());

        await expect(loading).resolves.toBe(true);
        expect(store.rootEvents.map((event) => event.id)).toEqual(['m1', 'm90']);
        expect(store.isLoadingMore).toBe(false);
        store.dispose();
      }
    );

    it('reads the page again after the refresh failed', async () => {
      const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {});
      const { store, reads, loading } = await pagingStore();
      const refreshing = store.refreshCurrentWindow(null).catch(() => {});
      reads[0]!.resolve(older());
      reads[1]!.reject(new ConnectError('offline', Code.Unavailable));
      await refreshing;
      await settle();
      reads[2]!.resolve(older());
      await expect(loading).resolves.toBe(true);
      store.dispose();
      consoleError.mockRestore();
    });

    it('does not read again when the refresh reached the start', async () => {
      const { store, reads, loading } = await pagingStore();
      void store.refreshCurrentWindow(null);
      reads[0]!.resolve(older());
      reads[1]!.resolve(latest(false));
      await expect(loading).resolves.toBe(false);
      expect(reads).toHaveLength(2);
      store.dispose();
    });

    it.each([
      ['a reset', (store: MessagesStore) => store.resetProjectionState()],
      ['access loss', (store: MessagesStore) => store.clearForAccessRevocation()],
      ['a jump', (store: MessagesStore) => void store.jumpToLatest()],
      ['disposal', (store: MessagesStore) => store.dispose()]
    ])('does not read again after %s', async (_name, supersede) => {
      const { store, getRoomEvents, reads, loading } = await pagingStore();
      void store.refreshCurrentWindow(null);
      supersede(store);
      const calls = getRoomEvents.mock.calls.length;
      reads[0]!.resolve(older());
      reads[1]!.resolve(latest());
      await expect(loading).resolves.toBe(false);
      await settle();
      expect(getRoomEvents).toHaveBeenCalledTimes(calls);
      expect(store.events.some((event) => event.id === 'm1')).toBe(false);
      store.dispose();
    });
  });

  it('does not read an older page for a refresh that starts after disposal', async () => {
    const older = deferred<EventConnectionPage>();
    const { store, getRoomEvents } = await historicalRoomStore();
    getRoomEvents.mockClear();
    getRoomEvents.mockReturnValueOnce(older.promise);
    const loading = store.loadMore();
    store.dispose();
    const refreshing = store.refreshCurrentWindow(null);
    older.resolve(pageFromEvent(threadMessageEvent('m1')));

    await refreshing;
    await expect(loading).resolves.toBe(false);
    // The older page and the refresh.
    expect(getRoomEvents).toHaveBeenCalledTimes(2);
    expect(store.events.some((event) => event.id === 'm1')).toBe(false);
  });

  it('moves past a newer page whose events are all hidden', async () => {
    const { store, getRoomEvents } = await historicalRoomStore();
    getRoomEvents.mockResolvedValueOnce({
      events: [],
      endCursor: 'after-hidden',
      hasOlder: true,
      hasNewer: true
    });

    await expect(store.loadNewer()).resolves.toEqual({ status: 'loaded', hasNewer: true });
    await expect(store.loadNewer()).resolves.toEqual({ status: 'loaded', hasNewer: false });

    expect(getRoomEvents).toHaveBeenLastCalledWith(
      expect.objectContaining({ after: 'after-hidden' })
    );
    expect(store.rootEvents.map((event) => event.id)).toEqual(['m10', 'm90']);
    store.dispose();
  });

  describe('page errors', () => {
    const offline = new ConnectError('offline', Code.Unavailable);
    beforeEach(() => {
      vi.spyOn(console, 'error').mockImplementation(() => {});
    });
    afterEach(() => {
      vi.mocked(console.error).mockRestore();
    });

    /** A historical window whose next pages failed in both directions. */
    async function failedPages() {
      const context = await historicalRoomStore();
      context.getRoomEvents.mockRejectedValueOnce(offline).mockRejectedValueOnce(offline);
      await expect(context.store.loadMore()).resolves.toBe(false);
      await expect(context.store.loadNewer()).resolves.toEqual({ status: 'failed' });
      expect(context.store.olderPageError).toBe(offline);
      expect(context.store.newerPageError).toBe(offline);
      return context;
    }

    it('keeps the error of each edge until that page loads', async () => {
      const { store, getRoomEvents } = await failedPages();
      const older = deferred<Awaited<ReturnType<RoomTimelineAPI['getRoomEvents']>>>();
      getRoomEvents.mockReturnValueOnce(older.promise);

      const retry = store.loadMore();
      expect(store.olderPageError).toBe(offline);
      older.resolve(pageFromEvent(threadMessageEvent('m1')));
      await expect(retry).resolves.toBe(true);
      expect(store.olderPageError).toBeNull();
      expect(store.newerPageError).toBe(offline);

      await store.loadNewer();
      expect(store.newerPageError).toBeNull();
      store.dispose();
    });

    it.each([
      ['a jump', (store: MessagesStore) => store.jumpToMessage('m20')],
      ['the latest window', (store: MessagesStore) => store.jumpToLatest()],
      ['a refresh', (store: MessagesStore) => store.refreshCurrentWindow(null)],
      ['a reset', async (store: MessagesStore) => store.resetProjectionState()]
    ])('clears both errors when %s replaces the window', async (_name, replace) => {
      const { store, getRoomEvents, getRoomEventsAround } = await failedPages();
      // A gap after the old window: a latest page that joins it keeps the older edge.
      getRoomEvents.mockResolvedValue({
        ...pageFromEvent(threadMessageEvent('m90')),
        hasOlder: true
      });
      getRoomEventsAround.mockResolvedValue(pageFromEvent(threadMessageEvent('m20')));
      await replace(store);
      expect(store.olderPageError).toBeNull();
      expect(store.newerPageError).toBeNull();
      store.dispose();
    });

    it('clears the older error when a joined refresh reaches the start', async () => {
      const { store, getRoomEvents } = await failedPages();
      getRoomEvents.mockResolvedValue({
        ...pageFromEvent(threadMessageEvent('m10')),
        hasOlder: false
      });
      await store.refreshCurrentWindow(null);
      expect(store.hasReachedStart).toBe(true);
      expect(store.olderPageError).toBeNull();
      store.dispose();
    });

    it('clears only the newer error when a forward refresh loads that page', async () => {
      const { store, getRoomEvents } = await failedPages();
      getRoomEvents.mockResolvedValue({
        ...pageFromEvent(threadMessageEvent('m11')),
        endCursor: 'after-m11',
        hasOlder: true,
        hasNewer: true
      });
      await store.refreshCurrentWindow('m10', true);
      expect(store.rootEvents.map((event) => event.id)).toEqual(['m10', 'm11']);
      expect(store.newerPageError).toBeNull();
      expect(store.olderPageError).toBe(offline);
      store.dispose();
    });

    it('ignores the failure of a page that a jump superseded', async () => {
      const { store, getRoomEvents, getRoomEventsAround } = await historicalRoomStore();
      getRoomEventsAround.mockResolvedValue(pageFromEvent(threadMessageEvent('m20')));
      const older = deferred<never>();
      const newer = deferred<never>();
      getRoomEvents.mockReturnValueOnce(older.promise).mockReturnValueOnce(newer.promise);
      const pages = [store.loadMore(), store.loadNewer()] as const;
      await store.jumpToMessage('m20');
      older.reject(offline);
      newer.reject(offline);

      await expect(pages[0]).resolves.toBe(false);
      await expect(pages[1]).resolves.toEqual({ status: 'superseded' });
      expect(store.olderPageError).toBeNull();
      expect(store.newerPageError).toBeNull();
      store.dispose();
    });
  });

  it('refreshes a historical window around the event that the host shows', async () => {
    const { store, getRoomEvents, getRoomEventsAround } = await historicalRoomStore();
    getRoomEvents.mockClear();
    store.setAnchor('m10');

    await store.refreshCurrentWindow(null);

    expect(getRoomEvents).not.toHaveBeenCalled();
    expect(getRoomEventsAround).toHaveBeenLastCalledWith(
      expect.objectContaining({ eventId: 'm10' })
    );
    expect(store.rootEvents.map((event) => event.id)).toEqual(['m10']);
    expect(store.needsLatestWindow).toBe(true);
    store.dispose();
  });

  it('refreshes around the next message when the host anchor is gone', async () => {
    const { store, getRoomEventsAround } = await historicalRoomStore();
    store.ingestEvent(threadMessageEvent('m11'));
    store.setAnchor('m10');
    getRoomEventsAround.mockRejectedValueOnce(new ConnectError('gone', Code.NotFound));

    await expect(store.refreshCurrentWindow(null)).resolves.toMatchObject({ refreshed: true });

    expect(getRoomEventsAround).toHaveBeenLastCalledWith(
      expect.objectContaining({ eventId: 'm11' })
    );
    store.dispose();
  });

  it('becomes current when a refresh replaces a historical window without an anchor', async () => {
    const { store, getRoomEvents } = await historicalRoomStore();
    getRoomEvents.mockResolvedValueOnce({
      ...pageFromEvent(threadMessageEvent('m90')),
      hasOlder: true
    });

    await store.refreshCurrentWindow(null);

    expect(store.rootEvents.map((event) => event.id)).toEqual(['m90']);
    expect(store.isCurrent).toBe(true);
    store.dispose();
  });

  it('returns the host to its anchor after a failed jump', async () => {
    const { store, getRoomEventsAround } = await historicalRoomStore();
    // A completed jump replaces the anchor of the earlier window.
    expect(store.recoveryAnchor).toBeNull();
    store.setAnchor('m10');
    getRoomEventsAround.mockResolvedValueOnce({ events: [], hasOlder: false, hasNewer: false });

    await expect(store.jumpToMessage('gone')).resolves.toEqual({ status: 'missing' });

    expect(store.recoveryAnchor).toEqual({ eventId: 'm10' });
    expect(store.rootEvents.map((event) => event.id)).toEqual(['m10']);
    store.dispose();
  });

  it('serves already-loaded events by id without querying the timeline API', async () => {
    const loaded = threadMessageEvent('m1');
    const fake = new FakeQueryClient(
      roomEventsResult({
        events: [loaded],
        startCursor: null,
        endCursor: null,
        hasOlder: false,
        hasNewer: false
      })
    );
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );

    await settle();
    fake.queryMock.mockClear();

    expect(store.getEventById('m1')?.id).toBe(loaded.id);
    await store.ensureEvent('m1');

    expect(fake.queryMock).not.toHaveBeenCalled();
    store.dispose();
  });

  it('keeps an unopened thread reply in the preview cache without changing the room timeline', async () => {
    const target = threadMessageEvent('target', 'root');
    const timeline = fakeTimelineAPI({ getMessage: vi.fn(async () => target) });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();
    const echo = threadMessageEvent('echo');
    store.events = [
      {
        ...echo,
        event: {
          ...echo.event,
          echoOfEventId: 'reply',
          echoFromThreadRootEventId: 'root',
          inReplyTo: 'target'
        }
      }
    ];

    await Promise.all([store.ensureEvent('target'), store.ensureEvent('target')]);
    await store.ensureEvent('target');

    expect(store.getEventById('target')).toEqual(target);
    expect(store.events.map((event) => event.id)).toEqual(['echo']);
    expect(timeline.getMessage).toHaveBeenCalledExactlyOnceWith({
      roomId: 'room-1',
      eventId: 'target'
    });
    expect(timeline.getRoomEventsAround).not.toHaveBeenCalled();
    expect(timeline.getThreadEvents).not.toHaveBeenCalled();
    expect(timeline.getThreadEventsAround).not.toHaveBeenCalled();
    store.dispose();
  });

  it('caches an absent preview without adding a timeline row', async () => {
    const timeline = fakeTimelineAPI();
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();
    await store.ensureEvent('missing');
    await store.ensureEvent('missing');
    expect(store.getEventById('missing')).toBeNull();
    expect(store.events).toEqual([]);
    expect(timeline.getMessage).toHaveBeenCalledOnce();
    store.dispose();
  });

  describe.each([Code.NotFound, Code.PermissionDenied])('unavailable preview (%s)', (code) => {
    it('caches an unavailable preview without logging and fetches again after reset', async () => {
      const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
      const target = threadMessageEvent('target', 'root');
      const getMessage = vi
        .fn<RoomTimelineAPI['getMessage']>()
        .mockRejectedValue(new ConnectError('Unavailable target', code));
      const store = new MessagesStore(
        new FakeQueryClient() as unknown as ServerConnection,
        () => null,
        { roomId: 'room-1' },
        fakeTimelineAPI({ getMessage })
      );
      try {
        await settle();
        await Promise.all([store.ensureEvent('target'), store.ensureEvent('target')]);
        await store.ensureEvent('target');

        expect(getMessage).toHaveBeenCalledOnce();
        expect(store.getEventById('target')).toBeNull();
        expect(store.events).toEqual([]);
        expect(errorSpy).not.toHaveBeenCalled();

        store.resetProjectionState();
        getMessage.mockResolvedValue(target);
        await store.ensureEvent('target');

        expect(getMessage).toHaveBeenCalledTimes(2);
        expect(store.getEventById('target')).toEqual(target);
        expect(store.events).toEqual([]);
      } finally {
        store.dispose();
        errorSpy.mockRestore();
      }
    });

    it.each(['reset', 'revocation', 'replacement'] as const)(
      'discards an unavailable preview response after %s',
      async (boundary) => {
        const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
        const pendingRead = deferred<TimelineEventView | null>();
        const target = threadMessageEvent('target', 'root');
        const getMessage = vi
          .fn<RoomTimelineAPI['getMessage']>()
          .mockImplementationOnce(() => pendingRead.promise)
          .mockResolvedValue(target);
        const store = new MessagesStore(
          new FakeQueryClient() as unknown as ServerConnection,
          () => null,
          { roomId: 'room-1' },
          fakeTimelineAPI({ getMessage })
        );
        try {
          await settle();
          const loading = store.ensureEvent('target');
          if (boundary === 'revocation') store.clearForAccessRevocation();
          else store.resetProjectionState();
          if (boundary === 'replacement') await store.ensureEvent('target');

          pendingRead.reject(new ConnectError('Unavailable target', code));
          await loading;

          expect(errorSpy).not.toHaveBeenCalled();
          if (boundary === 'replacement') {
            expect(store.getEventById('target')).toEqual(target);
          } else {
            expect(store.getEventById('target')).toBeUndefined();
            if (boundary === 'revocation') {
              expect(store.ensureEvent('target')).toBeUndefined();
              expect(getMessage).toHaveBeenCalledOnce();
              store.restoreAfterAccessGrant();
            }
            await store.ensureEvent('target');
            expect(store.getEventById('target')).toEqual(target);
          }
          expect(getMessage).toHaveBeenCalledTimes(2);
        } finally {
          store.dispose();
          errorSpy.mockRestore();
        }
      }
    );
  });

  it('deduplicates concurrent off-window event fetches', async () => {
    const target = threadMessageEvent('target');
    const fake = new FakeQueryClient([
      roomEventsResult({
        events: [],
        startCursor: null,
        endCursor: null,
        hasOlder: false,
        hasNewer: false
      }),
      { room: { event: target } }
    ]);
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );

    await settle();
    fake.queryMock.mockClear();

    await Promise.all([store.ensureEvent('target'), store.ensureEvent('target')]);

    expect(store.getEventById('target')?.id).toBe('target');
    expect(fake.queryMock).toHaveBeenCalledOnce();
    store.dispose();
  });

  it('rejects an in-flight preview from before reset without losing its replacement request', async () => {
    type PreviewMessage = Awaited<ReturnType<RoomTimelineAPI['getMessage']>>;
    const staleRead = deferred<PreviewMessage>();
    const replacementRead = deferred<PreviewMessage>();
    const getMessage = vi
      .fn<RoomTimelineAPI['getMessage']>()
      .mockImplementationOnce(() => staleRead.promise)
      .mockImplementationOnce(() => replacementRead.promise);
    const timeline = fakeTimelineAPI({ getMessage });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();

    const stale = store.ensureEvent('preview');
    store.resetProjectionState();
    const replacement = store.ensureEvent('preview');
    staleRead.resolve(threadMessageEvent('preview'));
    await stale;

    expect(store.getEventById('preview')).toBeUndefined();
    expect(store.ensureEvent('preview')).toBe(replacement);

    replacementRead.resolve({ ...threadMessageEvent('preview'), actorId: 'current' });
    await replacement;
    expect(store.getEventById('preview')).toMatchObject({ id: 'preview', actorId: 'current' });
    expect(getMessage).toHaveBeenCalledTimes(2);
    store.dispose();
  });

  it('rejects an in-flight preview after access revocation and blocks new preview reads', async () => {
    type PreviewMessage = Awaited<ReturnType<RoomTimelineAPI['getMessage']>>;
    const revokedRead = deferred<PreviewMessage>();
    const getMessage = vi.fn<RoomTimelineAPI['getMessage']>(() => revokedRead.promise);
    const timeline = fakeTimelineAPI({ getMessage });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();

    const loading = store.ensureEvent('preview');
    store.clearForAccessRevocation();
    expect(store.ensureEvent('another-preview')).toBeUndefined();
    revokedRead.resolve(threadMessageEvent('preview'));
    await loading;

    expect(store.getEventById('preview')).toBeUndefined();
    expect(getMessage).toHaveBeenCalledOnce();
    store.dispose();
  });

  it('rejects an in-flight preview after its message is deleted', async () => {
    type PreviewMessage = Awaited<ReturnType<RoomTimelineAPI['getMessage']>>;
    const pendingRead = deferred<PreviewMessage>();
    const timeline = fakeTimelineAPI({
      getMessage: vi.fn(() => pendingRead.promise)
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();

    const loading = store.ensureEvent('preview');
    store.applyMessageRetraction('preview', '2026-05-27T00:00:02.000Z');
    pendingRead.resolve(threadMessageEvent('preview'));
    await loading;

    expect(store.getEventById('preview')).toBeUndefined();
    store.dispose();
  });

  it('keeps a delayed primary timeline response behind its message tombstone', async () => {
    type AroundPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEventsAround']>>;
    const pendingRead = deferred<AroundPage>();
    const timeline = fakeTimelineAPI({
      getRoomEventsAround: vi.fn(() => pendingRead.promise)
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();
    store.events = [threadMessageEvent('main') as never];
    const refreshing = store.refreshCurrentWindow('main');

    store.applyMessageRetraction('main', '2026-05-27T00:00:02.000Z');
    pendingRead.resolve(pageFromEvent(threadMessageEvent('main')));
    await refreshing;

    expect(store.getEventById('main')?.event).toMatchObject({
      body: null,
      attachments: [],
      deletedAt: '2026-05-27T00:00:02.000Z'
    });
    store.dispose();
  });

  it('tombstones linked and retained previews at deletion boundaries', async () => {
    const linkedEcho = {
      ...threadMessageEvent('echo'),
      event: { ...threadMessageEvent('echo').event, echoOfEventId: 'original' }
    };
    const timeline = fakeTimelineAPI({
      getMessage: vi.fn(async ({ eventId }) =>
        eventId === 'echo' ? linkedEcho : threadMessageEvent(eventId)
      )
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();
    await store.ensureEvent('echo');
    await store.ensureEvent('retained');

    store.applyMessageRetraction('original', '2026-05-27T00:00:02.000Z');
    store.applyMessageRetraction('retained', '2026-05-27T00:00:03.000Z');

    expect(store.getEventById('echo')?.event).toMatchObject({
      body: null,
      attachments: [],
      deletedAt: '2026-05-27T00:00:02.000Z'
    });
    expect(store.getEventById('retained')?.event).toMatchObject({
      body: null,
      attachments: [],
      deletedAt: '2026-05-27T00:00:03.000Z'
    });
    store.dispose();
  });

  it('does not cache transient off-window event fetch errors as missing', async () => {
    const target = threadMessageEvent('target');
    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
    const fake = new FakeQueryClient([
      roomEventsResult({
        events: [],
        startCursor: null,
        endCursor: null,
        hasOlder: false,
        hasNewer: false
      }),
      { data: null, error: new Error('temporary failure') },
      { room: { event: target } }
    ]);
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );

    await settle();
    fake.queryMock.mockClear();

    await store.ensureEvent('target');
    expect(store.getEventById('target')).toBeUndefined();

    await store.ensureEvent('target');

    expect(store.getEventById('target')?.id).toBe('target');
    expect(fake.queryMock).toHaveBeenCalledTimes(2);
    errorSpy.mockRestore();
    store.dispose();
  });

  it('applies a shared message read without refetching', async () => {
    const fake = new FakeQueryClient({
      room: {
        events: {
          events: [
            {
              id: 'm1',
              createdAt: '2026-05-27T00:00:00Z',
              actorId: 'u1',
              actor: null,
              event: {
                kind: TimelineEventKind.MessagePosted,
                roomId: 'room-1',
                body: 'before',
                attachments: [],
                linkPreview: null,
                updatedAt: null,
                inReplyTo: null,
                threadRootEventId: null,
                echoOfEventId: null,
                echoFromThreadRootEventId: null,
                replyCount: 0,
                lastReplyAt: null,
                threadParticipants: [],
                viewerIsFollowingThread: null
              }
            }
          ],
          hasOlder: false,
          hasNewer: false
        }
      }
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );

    await settle();
    fake.queryMock.mockClear();

    const row = threadMessageEvent('m1');
    store.captureMessageReconciliation(new Set(['m1']))(
      'm1',
      { ...row, event: { ...row.event, body: 'after', updatedAt: '2026-05-27T00:00:01.000Z' } },
      false
    );

    expect(store.rootEvents[0].event).toMatchObject({
      body: 'after',
      updatedAt: '2026-05-27T00:00:01.000Z'
    });
    expect(fake.queryMock).not.toHaveBeenCalled();
    store.dispose();
  });

  it('confirms local deletion from the realtime retraction', async () => {
    const fake = new FakeQueryClient({
      room: {
        events: {
          events: [
            {
              id: 'm1',
              createdAt: '2026-05-27T00:00:00Z',
              actorId: 'u1',
              actor: null,
              event: {
                kind: TimelineEventKind.MessagePosted,
                roomId: 'room-1',
                body: 'before',
                attachments: [{ id: 'a1' }],
                linkPreview: null,
                updatedAt: null,
                inReplyTo: null,
                threadRootEventId: null,
                echoOfEventId: null,
                echoFromThreadRootEventId: null,
                replyCount: 0,
                lastReplyAt: null,
                threadParticipants: [],
                viewerIsFollowingThread: null
              }
            }
          ],
          hasOlder: false,
          hasNewer: false
        }
      }
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );

    await settle();
    fake.queryMock.mockClear();

    store.applyLocalMessageDeletion('m1');
    const provisionalMessage = store.rootEvents[0].event;
    if (!provisionalMessage) throw new Error('expected provisional message payload');
    expect(provisionalMessage).toMatchObject({ body: null, attachments: [] });
    expect(
      Number.isFinite(
        Date.parse('deletedAt' in provisionalMessage ? (provisionalMessage.deletedAt ?? '') : '')
      )
    ).toBe(true);

    store.applyMessageRetraction('m1', '2026-05-27T00:00:01.000Z');

    expect(store.rootEvents[0].event).toMatchObject({
      body: null,
      attachments: [],
      deletedAt: '2026-05-27T00:00:01.000Z'
    });
    expect(fake.queryMock).not.toHaveBeenCalled();
    store.dispose();
  });

  it('ignores timeline events for another room', async () => {
    const fake = new FakeQueryClient(
      roomEventsResult({
        events: [],
        startCursor: null,
        endCursor: null,
        hasOlder: false,
        hasNewer: false
      })
    );
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );

    await settle();
    fake.queryMock.mockClear();

    store.ingestEvent({
      ...roomSystemEvent('archive-other', TimelineEventKind.RoomArchived),
      event: {
        kind: TimelineEventKind.RoomArchived,
        roomId: 'room-2'
      }
    } as never);

    expect(store.rootEvents).toEqual([]);
    expect(fake.queryMock).not.toHaveBeenCalled();
    store.dispose();
  });

  it('inserts already-renderable room lifecycle events without refetching', async () => {
    const hydratedArchive = roomSystemEvent('archive-1', TimelineEventKind.RoomArchived, {
      id: 'u1',
      displayName: 'Alice'
    });
    const fake = new FakeQueryClient(
      roomEventsResult({
        events: [],
        startCursor: null,
        endCursor: null,
        hasOlder: false,
        hasNewer: false
      })
    );
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );

    await settle();
    fake.queryMock.mockClear();

    store.ingestEvent(hydratedArchive as never);

    expect(fake.queryMock).not.toHaveBeenCalled();
    expect(store.rootEvents).toHaveLength(1);
    expect(store.rootEvents[0]).toMatchObject({
      id: 'archive-1',
      actor: { id: 'u1', displayName: 'Alice' },
      event: { kind: TimelineEventKind.RoomArchived, roomId: 'room-1' }
    });
    store.dispose();
  });

  it('inserts already-renderable call lifecycle events without refetching', async () => {
    const fake = new FakeQueryClient(
      roomEventsResult({
        events: [],
        startCursor: null,
        endCursor: null,
        hasOlder: false,
        hasNewer: false
      })
    );
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );

    await settle();
    fake.queryMock.mockClear();

    store.ingestEvent(roomSystemEvent('call-started-1', TimelineEventKind.CallStarted) as never);
    store.ingestEvent(roomSystemEvent('call-ended-1', TimelineEventKind.CallEnded) as never);

    expect(fake.queryMock).not.toHaveBeenCalled();
    expect(store.rootEvents.map((event) => event.event.kind)).toEqual([
      TimelineEventKind.CallStarted,
      TimelineEventKind.CallEnded
    ]);
    store.dispose();
  });

  it('inserts already-renderable Threading Mode changes without refetching', async () => {
    const fake = new FakeQueryClient(
      roomEventsResult({
        events: [],
        startCursor: null,
        endCursor: null,
        hasOlder: false,
        hasNewer: false
      })
    );
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );

    await settle();
    fake.queryMock.mockClear();

    store.ingestEvent(
      roomSystemEvent('threading-mode-1', TimelineEventKind.RoomThreadingModeChanged) as never
    );

    expect(fake.queryMock).not.toHaveBeenCalled();
    expect(store.rootEvents).toMatchObject([
      {
        id: 'threading-mode-1',
        event: {
          kind: TimelineEventKind.RoomThreadingModeChanged,
          roomId: 'room-1',
          threadingMode: RoomThreadingMode.ENCOURAGED
        }
      }
    ]);
    store.dispose();
  });

  it('refreshes a loaded message from its authoritative timeline row', async () => {
    const fake = new FakeQueryClient([
      roomEventsResult({
        events: [threadMessageEvent('m1')],
        startCursor: 'tl:cursor-1',
        endCursor: 'tl:cursor-1',
        hasOlder: false,
        hasNewer: false
      }),
      { room: { event: messageWithReaction('m1', 'heart') } }
    ]);
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );

    await settle();
    fake.queryMock.mockClear();

    await store.refreshCurrentWindow('m1');

    expect(fake.queryMock).toHaveBeenCalledOnce();
    expect(fake.queryMock.mock.calls[0][1]).toEqual({
      roomId: 'room-1',
      eventId: 'm1',
      limit: 50
    });
    expect(fake.queryMock.mock.calls[0][2]).toEqual({ requestPolicy: 'network-only' });
    expect(store.rootEvents[0].event).toMatchObject({
      reactions: [{ emoji: 'heart', count: 1 }]
    });
    store.dispose();
  });

  it('refreshes a visible echo from its authoritative timeline row', async () => {
    const baseEcho = threadMessageEvent('echo');
    const echo = {
      ...baseEcho,
      event: {
        ...baseEcho.event,
        body: 'reply',
        echoOfEventId: 'reply',
        echoFromThreadRootEventId: 'root'
      }
    };
    const updatedEcho = {
      ...echo,
      event: {
        ...echo.event,
        reactions: [{ emoji: 'heart', count: 1, hasReacted: false, users: [] }]
      }
    };
    const fake = new FakeQueryClient([
      roomEventsResult({
        events: [echo],
        startCursor: 'tl:cursor-1',
        endCursor: 'tl:cursor-1',
        hasOlder: false,
        hasNewer: false
      }),
      { room: { event: updatedEcho } }
    ]);
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );

    await settle();
    fake.queryMock.mockClear();

    await store.refreshCurrentWindow('echo');

    expect(fake.queryMock).toHaveBeenCalledOnce();
    expect(fake.queryMock.mock.calls[0][1]).toEqual({
      roomId: 'room-1',
      eventId: 'echo',
      limit: 50
    });
    expect(fake.queryMock.mock.calls[0][2]).toEqual({ requestPolicy: 'network-only' });
    expect(store.rootEvents[0].event).toMatchObject({
      reactions: [{ emoji: 'heart', count: 1 }]
    });
    store.dispose();
  });

  it('does not let a stale rollback overwrite an authoritative reaction refetch', async () => {
    const updated = messageWithReactionState('m1', {
      emoji: 'heart',
      count: 7,
      hasReacted: true
    });
    const fake = new FakeQueryClient();
    const timeline = fakeTimelineAPI({
      getRoomEvents: vi.fn(async () => ({
        events: [messageWithReaction('m1', 'heart') as never],
        startCursor: 'tl:cursor-1',
        endCursor: 'tl:cursor-1',
        hasOlder: false,
        hasNewer: false
      })),
      getRoomEventsAround: vi.fn(async () => pageFromEvent(updated))
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();

    const optimistic = store.beginOptimisticReaction({
      messageEventId: 'm1',
      emoji: 'heart',
      action: 'add'
    });

    await store.refreshCurrentWindow('m1');
    optimistic.rollback();

    expect(reactionsOf(store.rootEvents[0])).toMatchObject([
      { emoji: 'heart', count: 7, hasReacted: true }
    ]);
    store.dispose();
  });

  it('does not let a stale thread-follow rollback overwrite an authoritative refetch', async () => {
    const event = threadMessageEvent('m1');
    const updated = {
      ...event,
      event: {
        ...event.event,
        viewerIsFollowingThread: true
      }
    };
    const fake = new FakeQueryClient();
    const timeline = fakeTimelineAPI({
      getRoomEvents: vi.fn(async () => ({
        events: [threadMessageEvent('m1') as never],
        startCursor: 'tl:cursor-1',
        endCursor: 'tl:cursor-1',
        hasOlder: false,
        hasNewer: false
      })),
      getRoomEventsAround: vi.fn(async () => pageFromEvent(updated))
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();

    const optimistic = store.beginOptimisticThreadFollow('m1', true);

    await store.refreshCurrentWindow('m1');
    optimistic.rollback();

    expect(store.rootEvents[0].event).toMatchObject({
      viewerIsFollowingThread: true
    });
    store.dispose();
  });

  it('patches and rolls back optimistic reactions in the preview cache', async () => {
    const fake = new FakeQueryClient();
    const timeline = fakeTimelineAPI({
      getMessage: vi.fn(async () => messageWithReaction('preview', 'heart'))
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();
    await store.ensureEvent('preview');

    const optimistic = store.beginOptimisticReaction({
      messageEventId: 'preview',
      emoji: 'heart',
      action: 'add'
    });

    expect(reactionsOf(store.getEventById('preview')!)).toMatchObject([
      { emoji: 'heart', count: 2, hasReacted: true }
    ]);

    optimistic.rollback();

    expect(reactionsOf(store.getEventById('preview')!)).toMatchObject([
      { emoji: 'heart', count: 1, hasReacted: false }
    ]);
    store.dispose();
  });

  it('hides only the echo when an echo is retracted', async () => {
    const fake = new FakeQueryClient({
      room: {
        events: {
          events: [
            {
              id: 'root',
              createdAt: '2026-05-27T00:00:00Z',
              actorId: 'u1',
              actor: null,
              event: {
                kind: TimelineEventKind.MessagePosted,
                roomId: 'room-1',
                body: 'root',
                attachments: [],
                linkPreview: null,
                updatedAt: null,
                inReplyTo: null,
                threadRootEventId: null,
                echoOfEventId: null,
                echoFromThreadRootEventId: null,
                replyCount: 1,
                lastReplyAt: null,
                threadParticipants: [],
                viewerIsFollowingThread: null
              }
            },
            {
              id: 'echo',
              createdAt: '2026-05-27T00:00:01Z',
              actorId: 'u1',
              actor: null,
              event: {
                kind: TimelineEventKind.MessagePosted,
                roomId: 'room-1',
                body: 'reply',
                attachments: [],
                linkPreview: null,
                updatedAt: null,
                inReplyTo: null,
                threadRootEventId: null,
                echoOfEventId: 'reply',
                echoFromThreadRootEventId: 'root',
                replyCount: 0,
                lastReplyAt: null,
                threadParticipants: [],
                viewerIsFollowingThread: null
              }
            }
          ],
          hasOlder: false,
          hasNewer: false
        }
      }
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );

    await settle();
    fake.queryMock.mockClear();

    store.applyMessageRetraction('echo', '2026-05-27T00:00:02.000Z');

    expect(store.rootEvents.map((event) => event.id)).toEqual(['root']);
    expect(fake.queryMock).not.toHaveBeenCalled();
    store.dispose();
  });

  it('tombstones visible echoes when the original reply is retracted', async () => {
    const fake = new FakeQueryClient({
      room: {
        events: {
          events: [
            {
              id: 'echo',
              createdAt: '2026-05-27T00:00:01Z',
              actorId: 'u1',
              actor: null,
              event: {
                kind: TimelineEventKind.MessagePosted,
                roomId: 'room-1',
                body: 'reply',
                attachments: [{ id: 'a1' }],
                linkPreview: null,
                updatedAt: null,
                inReplyTo: null,
                threadRootEventId: null,
                echoOfEventId: 'reply',
                echoFromThreadRootEventId: 'root',
                replyCount: 0,
                lastReplyAt: null,
                threadParticipants: [],
                viewerIsFollowingThread: null
              }
            }
          ],
          hasOlder: false,
          hasNewer: false
        }
      }
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );

    await settle();
    fake.queryMock.mockClear();

    store.applyMessageRetraction('reply', '2026-05-27T00:00:02.000Z');

    expect(store.rootEvents[0].event).toMatchObject({
      body: null,
      attachments: [],
      deletedAt: '2026-05-27T00:00:02.000Z'
    });
    expect(fake.queryMock).not.toHaveBeenCalled();
    store.dispose();
  });

  it('runs an initial fetch when it is created', async () => {
    const fake = new FakeQueryClient({
      room: { events: { events: [], hasOlder: false, hasNewer: false } }
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );

    await settle();

    expect(fake.queryMock).toHaveBeenCalledTimes(1);
    store.dispose();
  });

  it('ingests a returned root room message immediately and dedupes later subscription delivery', async () => {
    const fake = new FakeQueryClient(
      roomEventsResult({
        events: [],
        startCursor: null,
        endCursor: null,
        hasOlder: false,
        hasNewer: false
      })
    );
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );
    const returnedPost = threadMessageEvent('m-local');

    await settle();
    fake.queryMock.mockClear();

    store.ingestEvent(returnedPost as never);
    expect(store.rootEvents.map((event) => event.id)).toEqual(['m-local']);

    store.ingestEvent(returnedPost as never);
    expect(store.rootEvents.map((event) => event.id)).toEqual(['m-local']);
    expect(fake.queryMock).not.toHaveBeenCalled();
    store.dispose();
  });

  it('applies a returned thread reply to the room root only once when subscription delivery follows', async () => {
    const fake = new FakeQueryClient(
      roomEventsResult({
        events: [threadMessageEvent('t1')],
        startCursor: null,
        endCursor: null,
        hasOlder: false,
        hasNewer: false
      })
    );
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );
    const returnedReply = threadMessageEvent('r1', 't1');

    await settle();

    store.ingestEvent(returnedReply as never);
    store.ingestEvent(returnedReply as never);

    expect(store.rootEvents[0].event).toMatchObject({ replyCount: 1 });
    store.dispose();
  });

  it.each(['other', 'root', 'deleted-root'])(
    'includes only the reply author when the first live reply arrives: %s',
    async (author) => {
      const store = new MessagesStore(
        new FakeQueryClient() as unknown as ServerConnection,
        () => null,
        { roomId: 'room-1' },
        fakeTimelineAPI()
      );
      await settle();
      const rootActor = {
        id: 'root',
        login: 'root',
        displayName: 'Root',
        presenceStatus: PresenceStatus.OFFLINE,
        deleted: author === 'deleted-root'
      };
      store.ingestEvent({ ...threadMessageEvent('t1'), actorId: 'root', actor: rootActor });
      const replyActor = {
        id: author === 'root' ? 'root' : 'other',
        login: 'reply',
        displayName: 'Reply',
        presenceStatus: PresenceStatus.OFFLINE
      };
      const reply = {
        ...threadMessageEvent('r1', 't1'),
        actorId: replyActor.id,
        actor: replyActor
      };
      store.ingestEvent(reply);
      store.ingestEvent(reply);
      expect(store.rootEvents[0].event).toMatchObject({
        replyCount: 1,
        threadParticipants: [replyActor]
      });
      store.dispose();
    }
  );

  it('soft-refreshes the latest room window without entering initial loading', async () => {
    const fake = new FakeQueryClient([
      roomEventsResult({
        events: [threadMessageEvent('m1')],
        startCursor: 'tl:cursor-1',
        endCursor: 'tl:cursor-1',
        hasOlder: false,
        hasNewer: false
      }),
      roomEventsResult({
        events: [messageWithReaction('m1', 'heart'), threadMessageEvent('m2')],
        startCursor: 'tl:cursor-1',
        endCursor: 'tl:cursor-2',
        hasOlder: false,
        hasNewer: false
      })
    ]);
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );

    await settle();
    fake.queryMock.mockClear();

    await store.refreshCurrentWindow();
    await settle();

    expect(store.isInitialLoading).toBe(false);
    expect(store.rootEvents.map((event) => event.id)).toEqual(['m1', 'm2']);
    expect(store.rootEvents[0].event).toMatchObject({
      reactions: [{ emoji: 'heart', count: 1 }]
    });
    expect(fake.queryMock).toHaveBeenCalledOnce();
    expect(fake.queryMock.mock.calls[0][1]).toEqual({ roomId: 'room-1', limit: 50 });
    expect(fake.queryMock.mock.calls[0][2]).toEqual({ requestPolicy: 'network-only' });
    store.dispose();
  });

  it('keeps the event array stable when a latest soft-refresh is unchanged', async () => {
    const fake = new FakeQueryClient([
      roomEventsResult({
        events: [threadMessageEvent('m1'), threadMessageEvent('m2')],
        startCursor: 'tl:cursor-1',
        endCursor: 'tl:cursor-2',
        hasOlder: false,
        hasNewer: false
      }),
      roomEventsResult({
        events: [threadMessageEvent('m1'), threadMessageEvent('m2')],
        startCursor: 'tl:cursor-1',
        endCursor: 'tl:cursor-2',
        hasOlder: false,
        hasNewer: false
      })
    ]);
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );

    await settle();
    const previousEvents = store.events;

    const result = await store.refreshCurrentWindow();
    await settle();

    expect(result).toMatchObject({ refreshed: true, changed: false });
    expect(store.events).toBe(previousEvents);
    expect(store.rootEvents.map((event) => event.id)).toEqual(['m1', 'm2']);
    store.dispose();
  });

  it('treats an authorization loss during soft refresh as an expected unavailable window', async () => {
    const getRoomEvents = vi
      .fn<RoomTimelineAPI['getRoomEvents']>()
      .mockResolvedValueOnce(emptyPage())
      .mockRejectedValueOnce(new ConnectError('permission denied', Code.PermissionDenied));
    const store = new MessagesStore(
      {} as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      fakeTimelineAPI({ getRoomEvents })
    );
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => undefined);

    await settle();
    const result = await store.refreshCurrentWindow();

    expect(result).toEqual({ hasOlder: false, hasNewer: false, refreshed: false, changed: false });
    expect(consoleError).not.toHaveBeenCalled();
    store.dispose();
  });

  it('treats authorization loss during authoritative restoration as expected', async () => {
    const getRoomEvents = vi
      .fn<RoomTimelineAPI['getRoomEvents']>()
      .mockResolvedValueOnce(pageFromEvent(threadMessageEvent('m1')))
      .mockRejectedValueOnce(new ConnectError('permission denied', Code.PermissionDenied));
    const timeline = fakeTimelineAPI({
      getRoomEvents,
      getRoomEventsAround: vi.fn(async () => ({
        events: [threadMessageEvent('historical') as never],
        startCursor: 'tl:historical',
        endCursor: 'tl:historical',
        hasOlder: true,
        hasNewer: true
      }))
    });
    const store = new MessagesStore(
      {} as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => undefined);

    await settle();
    await store.jumpToMessage('historical');
    await expect(store.restoreLatestWindow()).resolves.toBe(false);

    expect(store.rootEvents).toEqual([]);
    expect(consoleError).not.toHaveBeenCalled();
    store.dispose();
  });

  it('preserves the loaded room window when a latest soft-refresh adds newer events', async () => {
    const fake = new FakeQueryClient([
      roomEventsResult({
        events: [threadMessageEvent('m1'), threadMessageEvent('m2'), threadMessageEvent('m3')],
        startCursor: 'tl:cursor-1',
        endCursor: 'tl:cursor-3',
        hasOlder: false,
        hasNewer: false
      }),
      roomEventsResult({
        events: [threadMessageEvent('m3'), threadMessageEvent('m4')],
        startCursor: 'tl:cursor-3',
        endCursor: 'tl:cursor-4',
        hasOlder: true,
        hasNewer: false
      })
    ]);
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );

    await settle();

    const result = await store.refreshCurrentWindow();
    await settle();

    expect(result).toMatchObject({ refreshed: true, changed: true });
    expect(store.rootEvents.map((event) => event.id)).toEqual(['m1', 'm2', 'm3', 'm4']);
    store.dispose();
  });

  it('replaces a disjoint latest room refresh so older pagination can bridge gaps', async () => {
    const fake = new FakeQueryClient([
      roomEventsResult({
        events: [threadMessageEvent('m1'), threadMessageEvent('m2')],
        startCursor: 'tl:cursor-1',
        endCursor: 'tl:cursor-2',
        hasOlder: false,
        hasNewer: false
      }),
      roomEventsResult({
        events: [threadMessageEvent('m5'), threadMessageEvent('m6')],
        startCursor: 'tl:cursor-5',
        endCursor: 'tl:cursor-6',
        hasOlder: true,
        hasNewer: false
      }),
      roomEventsResult({
        events: [threadMessageEvent('m3'), threadMessageEvent('m4')],
        startCursor: 'tl:cursor-3',
        endCursor: 'tl:cursor-4',
        hasOlder: false,
        hasNewer: true
      })
    ]);
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );

    await settle();
    fake.queryMock.mockClear();

    const result = await store.refreshCurrentWindow();
    await settle();

    expect(result).toMatchObject({ refreshed: true, changed: true });
    expect(store.rootEvents.map((event) => event.id)).toEqual(['m5', 'm6']);
    expect(store.hasReachedStart).toBe(false);

    await store.loadMore();
    await settle();

    expect(fake.queryMock.mock.calls[1][0]).toBe('timeline:before');
    expect(fake.queryMock.mock.calls[1][1]).toEqual({
      roomId: 'room-1',
      limit: 50,
      before: 'tl:cursor-5'
    });
    expect(store.rootEvents.map((event) => event.id)).toEqual(['m3', 'm4', 'm5', 'm6']);
    expect(store.hasReachedStart).toBe(true);
    store.dispose();
  });

  it('soft-refreshes around an anchor event when one is provided', async () => {
    const fake = new FakeQueryClient([
      roomEventsResult({
        events: [threadMessageEvent('m1'), threadMessageEvent('m2'), threadMessageEvent('m3')],
        startCursor: 'tl:cursor-1',
        endCursor: 'tl:cursor-3',
        hasOlder: false,
        hasNewer: false
      }),
      {
        room: {
          eventsAround: {
            events: [messageWithReaction('m2', 'thumbsup')],
            targetIndex: 0,
            startCursor: 'tl:cursor-2',
            endCursor: 'tl:cursor-2',
            hasOlder: true,
            hasNewer: true
          }
        }
      }
    ]);
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );

    await settle();
    fake.queryMock.mockClear();

    await store.refreshCurrentWindow('m2');
    await settle();

    expect(store.rootEvents.map((event) => event.id)).toEqual(['m1', 'm2', 'm3']);
    expect(store.hasReachedStart).toBe(true);
    expect(store.rootEvents.find((event) => event.id === 'm2')?.event).toMatchObject({
      reactions: [{ emoji: 'thumbsup', count: 1 }]
    });
    expect(fake.queryMock.mock.calls[0][1]).toEqual({
      roomId: 'room-1',
      eventId: 'm2',
      limit: 50
    });
    expect(fake.queryMock.mock.calls[0][2]).toEqual({ requestPolicy: 'network-only' });
    store.dispose();
  });

  it('pages forward for an unseen realtime event instead of reading around it', async () => {
    const fake = new FakeQueryClient([
      roomEventsResult({
        events: [threadMessageEvent('m1'), threadMessageEvent('m2')],
        startCursor: 'tl:cursor-1',
        endCursor: 'tl:cursor-2',
        hasOlder: false,
        hasNewer: false
      }),
      roomEventsResult({
        events: [threadMessageEvent('m3')],
        startCursor: 'tl:cursor-3',
        endCursor: 'tl:cursor-3',
        hasOlder: true,
        hasNewer: false
      })
    ]);
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );

    await settle();
    fake.queryMock.mockClear();

    const result = await store.refreshCurrentWindow('m3', true);
    await settle();

    expect(result).toMatchObject({ refreshed: true, changed: true });
    expect(fake.queryMock).toHaveBeenCalledWith(
      'timeline:after',
      { roomId: 'room-1', limit: 50, after: 'tl:cursor-2' },
      { requestPolicy: 'network-only' }
    );
    expect(store.rootEvents.map((event) => event.id)).toEqual(['m1', 'm2', 'm3']);
    store.dispose();
  });

  it.each([
    { isBot: false, thread: false },
    { isBot: true, thread: false },
    { isBot: false, thread: true },
    { isBot: true, thread: true }
  ])('resolves a pending realtime author ($isBot, thread: $thread)', async ({ isBot, thread }) => {
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      thread ? { roomId: 'room-1', threadRootEventId: 'root' } : { roomId: 'room-1' },
      fakeTimelineAPI()
    );
    await settle();
    const posted = threadMessageEvent('m3', thread ? 'root' : null);
    store.ingestEvent({ ...posted, actorResolution: 'loading' });
    const apply = store.captureMessageReconciliation(new Set(['m3']));
    expect(store.events[0]).toMatchObject({ actor: null, actorResolution: 'loading' });
    apply('m3', { ...posted, actor: { ...messageAuthor, isBot } }, true);
    expect(store.events).toHaveLength(1);
    expect(store.events[0]?.actor).toMatchObject({ id: 'u1', isBot });
    expect(store.events[0]?.actorResolution).toBeUndefined();
    store.dispose();
  });

  it('keeps a deleted author private when a late shared read returns it', async () => {
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      fakeTimelineAPI()
    );
    await settle();
    const posted = threadMessageEvent('m3');
    store.ingestEvent({ ...posted, actorResolution: 'loading' });
    const apply = store.captureMessageReconciliation(new Set(['m3']));
    store.scrubUserReferences('u1');
    apply('m3', { ...posted, actor: messageAuthor }, true);
    expect(store.events[0]).toMatchObject({
      actor: null,
      actorResolution: 'deleted',
      event: { body: null }
    });
    store.dispose();
  });

  it.each([false, true])(
    'preserves a newer author response during a shared read (in place: %s)',
    async (inPlace) => {
      const store = new MessagesStore(
        new FakeQueryClient() as unknown as ServerConnection,
        () => null,
        { roomId: 'room-1' },
        fakeTimelineAPI()
      );
      await settle();
      const event = { ...threadMessageEvent('m3'), actorResolution: 'loading' as const };
      store.ingestEvent(event);
      const apply = store.captureMessageReconciliation(new Set(['m3']));
      const newer = { ...event, actorResolution: undefined, actor: messageAuthor };
      if (inPlace) {
        store.events[0].actor = newer.actor;
        store.events[0].actorResolution = undefined;
      } else store.events = [newer];
      apply('m3', { ...newer, actor: { ...messageAuthor, displayName: 'Old author' } }, true);
      expect(store.events[0]?.actor?.displayName).toBe('Author');
      store.dispose();
    }
  );

  it('inserts an unloaded row from a shared read only for a new post', async () => {
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      fakeTimelineAPI()
    );
    await settle();
    const apply = store.captureMessageReconciliation(new Set(['m3', 'm4']));
    apply('m3', threadMessageEvent('m3'), true);
    apply('m4', threadMessageEvent('m4'), false);
    expect(store.rootEvents.map((event) => event.id)).toEqual(['m3']);
    store.dispose();
  });

  it('reconciles a linked room echo as part of an anchored mutation refresh', async () => {
    const original = threadMessageEvent('reply1', 'root1');
    const echo = {
      ...threadMessageEvent('echo1'),
      event: { ...threadMessageEvent('echo1').event, echoOfEventId: 'reply1' }
    };
    const updatedEcho = {
      ...echo,
      event: {
        ...echo.event,
        reactions: [{ emoji: 'thumbsup', count: 1, hasReacted: true, users: [] }]
      }
    };
    const around = vi
      .fn()
      .mockResolvedValueOnce(pageFromEvent(updatedEcho))
      .mockResolvedValueOnce(emptyPage());
    const timeline = fakeTimelineAPI({ getRoomEventsAround: around });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();
    store.events = [echo as never];

    expect(store.refreshAnchorForMessageMutation(original.id)).toBe(echo.id);
    await store.refreshCurrentWindow(echo.id);
    expect(reactionsOf(store.rootEvents[0])).toMatchObject([
      { emoji: 'thumbsup', count: 1, hasReacted: true }
    ]);

    await store.refreshCurrentWindow(echo.id);
    expect(store.rootEvents).toEqual([]);
    store.dispose();
  });

  it('keeps live events ordered when anchored refresh races forward pagination', async () => {
    let resolveAnchoredRefresh!: (value: unknown) => void;
    const anchoredRefresh = new Promise((resolve) => {
      resolveAnchoredRefresh = resolve;
    });
    const fake = new FakeQueryClient([
      roomEventsResult({
        events: [
          threadMessageEvent('m1'),
          threadMessageEvent('m2'),
          threadMessageEvent('m3'),
          threadMessageEvent('m4'),
          threadMessageEvent('m5')
        ],
        startCursor: 'tl:cursor-1',
        endCursor: 'tl:cursor-5',
        hasOlder: false,
        hasNewer: true
      }),
      anchoredRefresh,
      roomEventsResult({
        events: [threadMessageEvent('m6'), threadMessageEvent('m7')],
        startCursor: 'tl:cursor-6',
        endCursor: 'tl:cursor-7',
        hasOlder: true,
        hasNewer: true
      })
    ]);
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );

    await settle();
    fake.queryMock.mockClear();

    const refresh = store.refreshCurrentWindow('m3');
    store.ingestEvent(threadMessageEvent('m8') as never);
    resolveAnchoredRefresh({
      room: {
        eventsAround: {
          events: [threadMessageEvent('m3'), threadMessageEvent('m4'), threadMessageEvent('m5')],
          targetIndex: 0,
          startCursor: 'tl:cursor-3',
          endCursor: 'tl:cursor-5',
          hasOlder: true,
          hasNewer: true
        }
      }
    });

    await refresh;
    await settle();
    expect(store.rootEvents.map((event) => event.id)).toEqual(['m1', 'm2', 'm3', 'm4', 'm5', 'm8']);
    await store.loadNewer();
    await settle();

    expect(store.rootEvents.map((event) => event.id)).toEqual([
      'm1',
      'm2',
      'm3',
      'm4',
      'm5',
      'm6',
      'm7',
      'm8'
    ]);
    store.dispose();
  });

  it('keeps backward pagination alive when an older page adds no new rows but has more history', async () => {
    const currentWindow = Array.from({ length: 10 }, (_, index) =>
      threadMessageEvent(`m${index + 10}`)
    );
    const fake = new FakeQueryClient();
    const timeline = fakeTimelineAPI({
      getRoomEvents: vi
        .fn()
        .mockResolvedValueOnce({
          events: currentWindow as never[],
          startCursor: 'tl:cursor-3',
          endCursor: 'tl:cursor-3',
          hasOlder: true,
          hasNewer: false
        })
        .mockResolvedValueOnce({
          events: [threadMessageEvent('m10') as never],
          startCursor: 'tl:cursor-2',
          endCursor: 'tl:cursor-2',
          hasOlder: true,
          hasNewer: false
        })
        .mockResolvedValueOnce({
          events: [threadMessageEvent('m1') as never],
          startCursor: 'tl:cursor-1',
          endCursor: 'tl:cursor-1',
          hasOlder: false,
          hasNewer: true
        })
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );

    await settle();

    await store.loadMore();
    await settle();

    expect(store.rootEvents.map((event) => event.id)).toEqual(
      currentWindow.map((event) => event.id)
    );
    expect(store.hasReachedStart).toBe(false);

    await store.loadMore();
    await settle();

    expect(store.rootEvents.map((event) => event.id)).toEqual([
      'm1',
      ...currentWindow.map((event) => event.id)
    ]);
    expect(store.hasReachedStart).toBe(true);
    expect(timeline.getRoomEvents).toHaveBeenNthCalledWith(2, {
      roomId: 'room-1',
      limit: 50,
      before: 'tl:cursor-3'
    });
    expect(timeline.getRoomEvents).toHaveBeenNthCalledWith(3, {
      roomId: 'room-1',
      limit: 50,
      before: 'tl:cursor-2'
    });
    store.dispose();
  });

  it('soft-refreshes a thread around an anchored reply', async () => {
    const fake = new FakeQueryClient();
    const timeline = fakeTimelineAPI({
      getThreadEvents: vi.fn(async () => ({
        events: [
          threadMessageEvent('t1') as never,
          threadMessageEvent('r18', 't1') as never,
          threadMessageEvent('r19', 't1') as never,
          threadMessageEvent('r20', 't1') as never
        ],
        startCursor: 'tl:cursor-18',
        endCursor: 'tl:cursor-20',
        hasOlder: true,
        hasNewer: true
      })),
      getThreadEventsAround: vi.fn(async () => ({
        events: [
          threadMessageEvent('t1') as never,
          threadMessageEvent('r19', 't1') as never,
          threadMessageWithReaction('r20', 't1', 'thumbsup') as never,
          threadMessageEvent('r21', 't1') as never
        ],
        startCursor: 'tl:cursor-19',
        endCursor: 'tl:cursor-21',
        hasOlder: true,
        hasNewer: true
      }))
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 't1' },
      timeline
    );

    await settle();
    fake.queryMock.mockClear();

    await store.refreshCurrentWindow('r20');
    await settle();

    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r18', 'r19', 'r20', 'r21']);
    expect(store.hasReachedStart).toBe(false);
    expect(store.threadEvents.find((event) => event.id === 'r20')?.event).toMatchObject({
      reactions: [{ emoji: 'thumbsup', count: 1 }]
    });
    expect(timeline.getThreadEventsAround).toHaveBeenCalledWith({
      roomId: 'room-1',
      threadRootEventId: 't1',
      eventId: 'r20',
      limit: 50
    });
    expect(fake.queryMock).not.toHaveBeenCalled();
    store.dispose();
  });

  it('updates the thread deadline when a shared read replaces a live preview', async () => {
    const preview = threadMessageEvent('reply', 'root');
    const deadline = '2026-10-15T12:00:30.000Z';
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 'root' },
      fakeTimelineAPI({
        getThreadEvents: vi.fn(async () => ({
          events: [],
          hasOlder: false,
          hasNewer: false,
          threadSlowModeNextPostAt: null
        }))
      })
    );
    await settle();
    store.ingestEvent(preview);
    expect(store.threadSlowModeNextPostAt).toBeNull();
    store.captureMessageReconciliation(new Set(['reply']))(
      'reply',
      { ...preview, event: { ...preview.event, threadSlowModeNextPostAt: deadline } },
      true
    );
    expect(store.events.filter((row) => row.id === 'reply')).toHaveLength(1);
    expect(store.threadSlowModeNextPostAt).toBe(deadline);
    store.dispose();
  });

  it('keeps thread deadlines independent and clears them on access loss', async () => {
    const fake = new FakeQueryClient();
    const deadlines: Record<string, string | null> = { a: '2026-10-15T12:00:30.000Z', b: null };
    const timeline = fakeTimelineAPI({
      getThreadEvents: vi.fn(async ({ threadRootEventId }) => ({
        events: [],
        hasOlder: false,
        hasNewer: false,
        threadSlowModeNextPostAt: deadlines[threadRootEventId]
      }))
    });
    const a = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 'a' },
      timeline
    );
    const b = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 'b' },
      timeline
    );
    await settle();
    expect(a.threadSlowModeNextPostAt).toBe(deadlines.a);
    expect(b.threadSlowModeNextPostAt).toBeNull();
    a.ingestEvent(threadMessageEvent('preview', 'a') as never);
    expect(a.threadSlowModeNextPostAt).toBe(deadlines.a);
    const otherReply = threadMessageEvent('other-reply', 'b');
    a.captureMessageReconciliation(new Set(['other-reply']))(
      'other-reply',
      { ...otherReply, event: { ...otherReply.event, threadSlowModeNextPostAt: null } },
      true
    );
    expect(a.threadSlowModeNextPostAt).toBe(deadlines.a);
    deadlines.a = null;
    await a.refreshCurrentWindow();
    expect(a.threadSlowModeNextPostAt).toBeNull();
    a.clearForAccessRevocation();
    expect(a.threadSlowModeNextPostAt).toBeUndefined();
    a.dispose();
    b.dispose();
  });

  it('keeps a live thread deadline when an older window response arrives', async () => {
    const timeline = fakeTimelineAPI({
      getThreadEvents: vi.fn(async () => ({
        events: [],
        hasOlder: false,
        hasNewer: false,
        threadSlowModeNextPostAt: null
      }))
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 'root' },
      timeline
    );
    await settle();
    let resolve!: (page: EventConnectionPage) => void;
    timeline.getThreadEvents = vi.fn(
      () =>
        new Promise<EventConnectionPage>((done) => {
          resolve = done;
        })
    );
    const refreshing = store.refreshCurrentWindow();
    const reply = threadMessageEvent('reply', 'root');
    const deadline = '2026-10-15T12:00:30.000Z';
    store.ingestEvent({
      ...reply,
      event: { ...reply.event, threadSlowModeNextPostAt: deadline }
    } as never);
    resolve({ events: [], hasOlder: false, hasNewer: false, threadSlowModeNextPostAt: null });
    await refreshing;
    expect(store.threadSlowModeNextPostAt).toBe(deadline);
    store.dispose();
  });

  it('keeps paging a thread after loading an older reply outside its window', async () => {
    const timeline = fakeTimelineAPI({
      getThreadEvents: vi
        .fn<RoomTimelineAPI['getThreadEvents']>()
        .mockResolvedValueOnce({
          events: [
            threadMessageEvent('t1') as never,
            threadMessageEvent('r80', 't1') as never,
            threadMessageEvent('r81', 't1') as never
          ],
          startCursor: 'tl:cursor-80',
          endCursor: 'tl:cursor-81',
          hasOlder: true,
          hasNewer: false
        })
        .mockResolvedValueOnce({
          events: [threadMessageEvent('r40', 't1') as never],
          startCursor: 'tl:cursor-40',
          endCursor: 'tl:cursor-40',
          hasOlder: true,
          hasNewer: true
        }),
      getThreadEventsAround: vi.fn(async () => ({
        events: [
          threadMessageEvent('t1') as never,
          threadMessageEvent('r1', 't1') as never,
          threadMessageEvent('r2', 't1') as never
        ],
        startCursor: 'tl:cursor-1',
        endCursor: 'tl:cursor-2',
        hasOlder: false,
        hasNewer: true
      }))
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 't1' },
      timeline
    );
    await settle();

    await store.refreshCurrentWindow('r2');

    // The loaded page reaches the thread start, but replies r3..r79 are still
    // missing between the two windows.
    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r1', 'r2', 'r80', 'r81']);
    expect(store.hasReachedStart).toBe(false);

    await store.loadMore();

    expect(timeline.getThreadEvents).toHaveBeenLastCalledWith({
      roomId: 'room-1',
      threadRootEventId: 't1',
      limit: 50,
      before: 'tl:cursor-80'
    });
    expect(store.threadEvents.map((event) => event.id)).toEqual([
      't1',
      'r1',
      'r2',
      'r40',
      'r80',
      'r81'
    ]);
    store.dispose();
  });

  it('replaces a thread window around a jump target and returns to the latest replies', async () => {
    const latest = {
      events: [
        threadMessageEvent('t1') as never,
        threadMessageEvent('r80', 't1') as never,
        threadMessageEvent('r81', 't1') as never
      ],
      startCursor: 'tl:cursor-80',
      endCursor: 'tl:cursor-81',
      hasOlder: true,
      hasNewer: false
    };
    const timeline = fakeTimelineAPI({
      getThreadEvents: vi.fn(async () => latest),
      getThreadEventsAround: vi.fn(async () => ({
        events: [
          threadMessageEvent('t1') as never,
          threadMessageEvent('r10', 't1') as never,
          threadMessageEvent('r11', 't1') as never
        ],
        startCursor: 'tl:cursor-10',
        endCursor: 'tl:cursor-11',
        hasOlder: true,
        hasNewer: true
      }))
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 't1' },
      timeline
    );
    await settle();

    await expect(store.jumpToMessage('r81')).resolves.toMatchObject(shown);
    expect(timeline.getThreadEventsAround).not.toHaveBeenCalled();

    await expect(store.jumpToMessage('r10')).resolves.toEqual({
      status: 'loaded',
      hasNewer: true,
      hasOlder: true
    });

    expect(timeline.getThreadEventsAround).toHaveBeenCalledWith({
      roomId: 'room-1',
      threadRootEventId: 't1',
      eventId: 'r10',
      limit: 50
    });
    // The window holds only the target's page, so no gap separates it from the latest replies.
    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r10', 'r11']);
    expect(store.hasReachedStart).toBe(false);

    await expect(store.jumpToLatest()).resolves.toBe(true);

    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r80', 'r81']);
    store.dispose();
  });

  it('keeps a live reply after newer thread pages that load in jumped mode', async () => {
    const timeline = fakeTimelineAPI({
      getThreadEvents: vi
        .fn<RoomTimelineAPI['getThreadEvents']>()
        .mockResolvedValueOnce({
          events: [threadMessageEvent('t1') as never, threadMessageEvent('r80', 't1') as never],
          startCursor: 'tl:cursor-80',
          endCursor: 'tl:cursor-80',
          hasOlder: true,
          hasNewer: false
        })
        .mockResolvedValueOnce({
          events: [
            threadMessageEvent('r12', 't1') as never,
            threadMessageEvent('r13', 't1') as never
          ],
          startCursor: 'tl:cursor-12',
          endCursor: 'tl:cursor-13',
          hasOlder: true,
          hasNewer: true
        }),
      getThreadEventsAround: vi.fn(async () => ({
        events: [threadMessageEvent('t1') as never, threadMessageEvent('r10', 't1') as never],
        startCursor: 'tl:cursor-10',
        endCursor: 'tl:cursor-10',
        hasOlder: true,
        hasNewer: true
      }))
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 't1' },
      timeline
    );
    await settle();
    await store.jumpToMessage('r10');

    store.ingestEvent(threadMessageEvent('r90', 't1'));
    await store.loadNewer();

    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r10', 'r12', 'r13', 'r90']);
    store.dispose();
  });

  it('returns a thread to its latest replies at a route boundary after a jump', async () => {
    const timeline = fakeTimelineAPI({
      getThreadEvents: vi.fn(async () => ({
        events: [threadMessageEvent('t1') as never, threadMessageEvent('r80', 't1') as never],
        startCursor: 'tl:cursor-80',
        endCursor: 'tl:cursor-80',
        hasOlder: true,
        hasNewer: false
      })),
      getThreadEventsAround: vi.fn(async () => ({
        events: [threadMessageEvent('t1') as never, threadMessageEvent('r10', 't1') as never],
        startCursor: 'tl:cursor-10',
        endCursor: 'tl:cursor-10',
        hasOlder: true,
        hasNewer: true
      }))
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 't1' },
      timeline
    );
    await settle();
    await store.jumpToMessage('r10');
    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r10']);

    await expect(store.restoreLatestWindow()).resolves.toBe(true);

    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r80']);
    store.dispose();
  });

  it('cancels a pending thread jump at a route boundary', async () => {
    type AroundPage = Awaited<ReturnType<RoomTimelineAPI['getThreadEventsAround']>>;
    const around = deferred<AroundPage>();
    const timeline = fakeTimelineAPI({
      getThreadEvents: vi.fn(async () => ({
        events: [threadMessageEvent('t1') as never, threadMessageEvent('r80', 't1') as never],
        startCursor: 'tl:cursor-80',
        endCursor: 'tl:cursor-80',
        hasOlder: true,
        hasNewer: false
      })),
      getThreadEventsAround: vi.fn(() => around.promise)
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 't1' },
      timeline
    );
    await settle();

    const jumping = store.jumpToMessage('r10');
    await store.restoreLatestWindow();
    around.resolve({
      events: [threadMessageEvent('t1') as never, threadMessageEvent('r10', 't1') as never],
      startCursor: 'tl:cursor-10',
      endCursor: 'tl:cursor-10',
      hasOlder: true,
      hasNewer: true
    });

    await expect(jumping).resolves.toMatchObject(notShown);
    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r80']);
    store.dispose();
  });

  it('lets a thread page older again after a refresh supersedes its page load', async () => {
    type ThreadPage = Awaited<ReturnType<RoomTimelineAPI['getThreadEvents']>>;
    const older = deferred<ThreadPage>();
    const latest = {
      events: [threadMessageEvent('t1') as never, threadMessageEvent('r80', 't1') as never],
      startCursor: 'tl:cursor-80',
      endCursor: 'tl:cursor-80',
      hasOlder: true,
      hasNewer: false
    };
    const timeline = fakeTimelineAPI({
      getThreadEvents: vi
        .fn<RoomTimelineAPI['getThreadEvents']>()
        .mockResolvedValueOnce(latest)
        .mockImplementationOnce(() => older.promise)
        .mockResolvedValue(latest)
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 't1' },
      timeline
    );
    await settle();

    const loading = store.loadMore();
    expect(store.isLoadingMore).toBe(true);
    await store.refreshCurrentWindow(null);
    older.resolve(latest);
    await loading;

    expect(store.isLoadingMore).toBe(false);
    store.dispose();
  });

  it('fails a thread jump whose target does not load', async () => {
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 't1' },
      fakeTimelineAPI()
    );
    await settle();

    await expect(store.jumpToMessage('missing')).resolves.toMatchObject(notShown);
    store.dispose();
  });

  it('fails a thread jump that a newer jump supersedes', async () => {
    type AroundPage = Awaited<ReturnType<RoomTimelineAPI['getThreadEventsAround']>>;
    const around = deferred<AroundPage>();
    const timeline = fakeTimelineAPI({
      getThreadEvents: vi.fn(async () => ({
        events: [threadMessageEvent('t1') as never, threadMessageEvent('r80', 't1') as never],
        startCursor: 'tl:cursor-80',
        endCursor: 'tl:cursor-80',
        hasOlder: true,
        hasNewer: false
      })),
      getThreadEventsAround: vi.fn(() => around.promise)
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 't1' },
      timeline
    );
    await settle();

    const first = store.jumpToMessage('r10');
    await expect(store.jumpToMessage('r80')).resolves.toMatchObject(shown);
    around.resolve({
      events: [threadMessageEvent('r10', 't1') as never],
      startCursor: 'tl:cursor-10',
      endCursor: 'tl:cursor-10',
      hasOlder: true,
      hasNewer: true
    });

    await expect(first).resolves.toMatchObject(notShown);
    store.dispose();
  });

  it('reaches the thread start when an older page joins the loaded window', async () => {
    const timeline = fakeTimelineAPI({
      getThreadEvents: vi.fn(async () => ({
        events: [
          threadMessageEvent('t1') as never,
          threadMessageEvent('r3', 't1') as never,
          threadMessageEvent('r4', 't1') as never
        ],
        startCursor: 'tl:cursor-3',
        endCursor: 'tl:cursor-4',
        hasOlder: true,
        hasNewer: false
      })),
      getThreadEventsAround: vi.fn(async () => ({
        events: [
          threadMessageEvent('t1') as never,
          threadMessageEvent('r1', 't1') as never,
          threadMessageEvent('r2', 't1') as never,
          threadMessageEvent('r3', 't1') as never
        ],
        startCursor: 'tl:cursor-1',
        endCursor: 'tl:cursor-3',
        hasOlder: false,
        hasNewer: true
      }))
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 't1' },
      timeline
    );
    await settle();

    await store.refreshCurrentWindow('r2');

    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r1', 'r2', 'r3', 'r4']);
    expect(store.hasReachedStart).toBe(true);
    store.dispose();
  });

  it('keeps a projection-updated thread root over an older in-flight query row', async () => {
    const fake = new FakeQueryClient();
    type ThreadPage = Awaited<ReturnType<RoomTimelineAPI['getThreadEvents']>>;
    let resolveThread!: (value: ThreadPage) => void;
    const timeline = fakeTimelineAPI({
      getThreadEvents: vi.fn(
        () =>
          new Promise<ThreadPage>((resolve) => {
            resolveThread = resolve;
          })
      )
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 't1' },
      timeline
    );

    const root = threadMessageEvent('t1');
    const updatedRoot = {
      ...root,
      event: { ...root.event, viewerIsFollowingThread: true }
    };
    store.events = [updatedRoot as never];
    resolveThread({
      events: [threadMessageEvent('t1') as never],
      startCursor: 'tl:t1',
      endCursor: 'tl:t1',
      hasOlder: false,
      hasNewer: false
    });
    await settle();

    expect(store.threadEvents[0].event).toMatchObject({ viewerIsFollowingThread: true });
    store.dispose();
  });

  it('keeps a changed thread root over an older in-flight refresh row', async () => {
    const fake = new FakeQueryClient();
    type ThreadPage = Awaited<ReturnType<RoomTimelineAPI['getThreadEventsAround']>>;
    let resolveRefresh!: (value: ThreadPage) => void;
    const timeline = fakeTimelineAPI({
      getThreadEvents: vi.fn(async () => ({
        events: [threadMessageEvent('t1') as never],
        startCursor: 'tl:t1',
        endCursor: 'tl:t1',
        hasOlder: false,
        hasNewer: false
      })),
      getThreadEventsAround: vi.fn(
        () =>
          new Promise<ThreadPage>((resolve) => {
            resolveRefresh = resolve;
          })
      )
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 't1' },
      timeline
    );
    await settle();

    const refreshing = store.refreshCurrentWindow('t1');
    store.setThreadRootFollowState('t1', true);
    resolveRefresh({
      events: [threadMessageEvent('t1') as never],
      startCursor: 'tl:t1',
      endCursor: 'tl:t1',
      hasOlder: false,
      hasNewer: false
    });
    await refreshing;

    expect(store.threadEvents[0].event).toMatchObject({ viewerIsFollowingThread: true });
    store.dispose();
  });

  it('soft-refreshes a thread around the root anchor without jumping to latest replies', async () => {
    const fake = new FakeQueryClient();
    const timeline = fakeTimelineAPI({
      getThreadEvents: vi.fn(async () => ({
        events: [
          threadMessageEvent('t1') as never,
          threadMessageEvent('r18', 't1') as never,
          threadMessageEvent('r19', 't1') as never,
          threadMessageEvent('r20', 't1') as never
        ],
        startCursor: 'tl:cursor-18',
        endCursor: 'tl:cursor-20',
        hasOlder: true,
        hasNewer: false
      })),
      getThreadEventsAround: vi.fn(async () => ({
        events: [
          threadMessageEvent('t1') as never,
          threadMessageEvent('r1', 't1') as never,
          threadMessageEvent('r2', 't1') as never,
          threadMessageEvent('r3', 't1') as never
        ],
        startCursor: 'tl:cursor-1',
        endCursor: 'tl:cursor-3',
        hasOlder: false,
        hasNewer: true
      }))
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 't1' },
      timeline
    );

    await settle();
    fake.queryMock.mockClear();

    await store.refreshCurrentWindow('t1');
    await settle();

    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r1', 'r2', 'r3']);
    expect(store.hasReachedStart).toBe(true);
    expect(timeline.getThreadEventsAround).toHaveBeenCalledWith({
      roomId: 'room-1',
      threadRootEventId: 't1',
      eventId: 't1',
      limit: 50
    });
    expect(fake.queryMock).not.toHaveBeenCalled();
    store.dispose();
  });

  it('replaces a disjoint latest thread refresh so older pagination can bridge gaps', async () => {
    const fake = new FakeQueryClient();
    const timeline = fakeTimelineAPI({
      getThreadEvents: vi
        .fn()
        .mockResolvedValueOnce({
          events: [
            threadMessageEvent('t1') as never,
            threadMessageEvent('r1', 't1') as never,
            threadMessageEvent('r2', 't1') as never
          ],
          startCursor: 'tl:cursor-1',
          endCursor: 'tl:cursor-2',
          hasOlder: false,
          hasNewer: false
        })
        .mockResolvedValueOnce({
          events: [
            threadMessageEvent('t1') as never,
            threadMessageEvent('r5', 't1') as never,
            threadMessageEvent('r6', 't1') as never
          ],
          startCursor: 'tl:cursor-5',
          endCursor: 'tl:cursor-6',
          hasOlder: true,
          hasNewer: false
        })
        .mockResolvedValueOnce({
          events: [
            threadMessageEvent('r3', 't1') as never,
            threadMessageEvent('r4', 't1') as never
          ],
          startCursor: 'tl:cursor-3',
          endCursor: 'tl:cursor-4',
          hasOlder: false,
          hasNewer: true
        })
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 't1' },
      timeline
    );

    await settle();

    const result = await store.refreshCurrentWindow(null);
    await settle();

    expect(result).toMatchObject({ refreshed: true, changed: true });
    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r5', 'r6']);
    expect(store.hasReachedStart).toBe(false);

    await store.loadMore();
    await settle();

    expect(timeline.getThreadEvents).toHaveBeenCalledTimes(3);
    expect(timeline.getThreadEvents).toHaveBeenLastCalledWith({
      roomId: 'room-1',
      threadRootEventId: 't1',
      limit: 50,
      before: 'tl:cursor-5'
    });
    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r3', 'r4', 'r5', 'r6']);
    expect(store.hasReachedStart).toBe(true);
    expect(fake.queryMock).not.toHaveBeenCalled();
    store.dispose();
  });

  it('dispose() is idempotent', () => {
    const fake = new FakeQueryClient();
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );
    store.dispose();
    expect(() => store.dispose()).not.toThrow();
  });
});

describe('MessagesStore — thread lifecycle ownership', () => {
  it('loads thread history through the injected timeline API', async () => {
    const fake = new FakeQueryClient();
    const timeline = fakeTimelineAPI({
      getThreadEvents: vi.fn(async () => ({
        events: [threadMessageEvent('t1') as never, threadMessageEvent('r1', 't1') as never],
        startCursor: 'tl:cursor-1',
        endCursor: 'tl:cursor-1',
        hasOlder: false,
        hasNewer: false
      }))
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 't1' },
      timeline
    );

    await settle();

    expect(timeline.getThreadEvents).toHaveBeenCalledWith({
      roomId: 'room-1',
      threadRootEventId: 't1',
      limit: 50
    });
    expect(fake.queryMock).not.toHaveBeenCalled();
    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r1']);
    store.dispose();
  });

  it('soft-refreshes a thread around an anchor through the injected timeline API', async () => {
    const fake = new FakeQueryClient();
    const timeline = fakeTimelineAPI({
      getThreadEvents: vi.fn(async () => ({
        events: [threadMessageEvent('t1') as never, threadMessageEvent('r18', 't1') as never],
        startCursor: 'tl:cursor-18',
        endCursor: 'tl:cursor-18',
        hasOlder: true,
        hasNewer: true
      })),
      getThreadEventsAround: vi.fn(async () => ({
        events: [
          threadMessageEvent('t1') as never,
          threadMessageEvent('r19', 't1') as never,
          threadMessageWithReaction('r20', 't1', 'thumbsup') as never,
          threadMessageEvent('r21', 't1') as never
        ],
        startCursor: 'tl:cursor-19',
        endCursor: 'tl:cursor-21',
        hasOlder: true,
        hasNewer: true
      }))
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 't1' },
      timeline
    );

    await settle();
    fake.queryMock.mockClear();

    await store.refreshCurrentWindow('r20');
    await settle();

    expect(timeline.getThreadEventsAround).toHaveBeenCalledWith({
      roomId: 'room-1',
      threadRootEventId: 't1',
      eventId: 'r20',
      limit: 50
    });
    expect(fake.queryMock).not.toHaveBeenCalled();
    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r18', 'r19', 'r20', 'r21']);
    expect(store.threadEvents.find((event) => event.id === 'r20')?.event).toMatchObject({
      reactions: [{ emoji: 'thumbsup', count: 1 }]
    });
    store.dispose();
  });

  it('ingests a returned thread reply immediately and dedupes later subscription delivery', async () => {
    const fake = new FakeQueryClient();
    const timeline = fakeTimelineAPI({
      getThreadEvents: vi.fn(async () => ({
        events: [threadMessageEvent('t1') as never],
        startCursor: null,
        endCursor: null,
        hasOlder: false,
        hasNewer: false
      }))
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 't1' },
      timeline
    );
    const returnedReply = threadMessageEvent('r1', 't1');

    await settle();
    fake.queryMock.mockClear();

    store.ingestEvent(returnedReply as never);
    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r1']);

    store.ingestEvent(returnedReply as never);
    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r1']);
    expect(fake.queryMock).not.toHaveBeenCalled();
    store.dispose();
  });

  it('ignores returned thread replies outside the active thread scope', async () => {
    const fake = new FakeQueryClient();
    const timeline = fakeTimelineAPI({
      getThreadEvents: vi.fn(async () => ({
        events: [threadMessageEvent('t1') as never],
        startCursor: null,
        endCursor: null,
        hasOlder: false,
        hasNewer: false
      }))
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 't1' },
      timeline
    );
    const otherThreadReply = threadMessageEvent('r-other-thread', 'other-thread');
    const otherRoomReplyBase = threadMessageEvent('r-other-room', 't1');
    const otherRoomReply = {
      ...otherRoomReplyBase,
      event: {
        ...otherRoomReplyBase.event,
        roomId: 'room-2'
      }
    };

    await settle();

    store.ingestEvent(otherThreadReply as never);
    store.ingestEvent(otherRoomReply as never);

    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1']);
    store.dispose();
  });

  it('links and unlinks visible echoes for thread replies from live events', async () => {
    const fake = new FakeQueryClient();
    const timeline = fakeTimelineAPI({
      getThreadEvents: vi.fn(async () => ({
        events: [threadMessageEvent('t1') as never, threadMessageEvent('reply1', 't1') as never],
        startCursor: 'tl:cursor-1',
        endCursor: 'tl:cursor-1',
        hasOlder: false,
        hasNewer: false
      }))
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 't1' },
      timeline
    );

    await settle();
    fake.queryMock.mockClear();

    store.ingestEvent({
      id: 'echo1',
      createdAt: '2026-05-27T00:00:02Z',
      actorId: 'u1',
      actor: null,
      event: {
        ...threadMessageEvent('echo1').event,
        echoOfEventId: 'reply1',
        echoFromThreadRootEventId: 't1'
      }
    } as never);

    expect(store.threadEvents.find((event) => event.id === 'reply1')?.event).toMatchObject({
      channelEchoEventId: 'echo1'
    });
    expect(store.refreshAnchorForMessageMutation('echo1')).toBe('reply1');

    store.applyMessageRetraction('echo1', '2026-05-27T00:00:03.000Z');

    expect(store.threadEvents.find((event) => event.id === 'reply1')?.event).toMatchObject({
      channelEchoEventId: null
    });
    expect(fake.queryMock).not.toHaveBeenCalled();
    store.dispose();
  });

  it('loads older reply pages when the first thread page is not complete', async () => {
    const fake = new FakeQueryClient();
    const timeline = fakeTimelineAPI({
      getThreadEvents: vi
        .fn()
        .mockResolvedValueOnce({
          events: [
            threadMessageEvent('t1') as never,
            threadMessageEvent('r51', 't1') as never,
            threadMessageEvent('r52', 't1') as never
          ],
          startCursor: 'tl:cursor-51',
          endCursor: 'tl:cursor-52',
          hasOlder: true,
          hasNewer: false
        })
        .mockResolvedValueOnce({
          events: [
            threadMessageEvent('r49', 't1') as never,
            threadMessageEvent('r50', 't1') as never
          ],
          startCursor: 'tl:cursor-49',
          endCursor: 'tl:cursor-50',
          hasOlder: false,
          hasNewer: true
        })
    });
    const store = new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 't1' },
      timeline
    );

    await settle();

    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r51', 'r52']);
    expect(store.hasReachedStart).toBe(false);

    await store.loadMore();
    await settle();

    expect(timeline.getThreadEvents).toHaveBeenCalledTimes(2);
    expect(timeline.getThreadEvents).toHaveBeenLastCalledWith({
      roomId: 'room-1',
      threadRootEventId: 't1',
      limit: 50,
      before: 'tl:cursor-51'
    });
    expect(fake.queryMock).not.toHaveBeenCalled();
    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r49', 'r50', 'r51', 'r52']);
    expect(store.hasReachedStart).toBe(true);

    store.dispose();
  });
});

describe('MessagesStore — reactive updates', () => {
  /** Record the rendered rows each time an observer of `events` re-runs. */
  function observeEvents(store: MessagesStore) {
    const runs: string[][] = [];
    const stop = effect(() => {
      runs.push(
        store.events.map((row) => {
          const payload = row.event as { body?: string | null; viewerIsFollowingThread?: unknown };
          return `${row.id}:${payload.body ?? '∅'}:${String(payload.viewerIsFollowingThread)}`;
        })
      );
    });
    return { runs, stop };
  }

  function roomWithMessage() {
    const fake = new FakeQueryClient({
      room: {
        events: { events: [threadMessageEvent('m1')], hasOlder: true, hasNewer: false }
      }
    });
    return new MessagesStore(
      fake as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timelineFromFixtures(fake)
    );
  }

  it('notifies observers when a message becomes a tombstone', async () => {
    const store = roomWithMessage();
    await settle();
    const { runs, stop } = observeEvents(store);
    store.applyMessageRetraction('m1', '2026-05-27T00:00:02.000Z');
    expect(runs.at(-1)?.[0]).toMatch(/^m1:∅:/);
    stop();
    store.dispose();
  });

  it('notifies observers once per new message', async () => {
    const store = roomWithMessage();
    await settle();
    const { runs, stop } = observeEvents(store);
    store.ingestEvent(threadMessageEvent('m2') as never);
    expect(runs.map((rows) => rows.map((row) => row.split(':')[0]))).toEqual([
      ['m1'],
      ['m1', 'm2']
    ]);
    stop();
    store.dispose();
  });

  it('notifies observers when the thread follow state changes', async () => {
    const store = roomWithMessage();
    await settle();
    const { runs, stop } = observeEvents(store);
    store.setThreadRootFollowState('m1', true);
    expect(runs.at(-1)?.[0]).toMatch(/:true$/);
    stop();
    store.dispose();
  });

  it('notifies observers when older rows are prepended', async () => {
    const timeline = fakeTimelineAPI({
      getRoomEvents: vi
        .fn()
        .mockResolvedValueOnce({
          events: [threadMessageEvent('m2') as never],
          startCursor: 'tl:2',
          endCursor: 'tl:2',
          hasOlder: true,
          hasNewer: false
        })
        .mockResolvedValueOnce({
          events: [threadMessageEvent('m1') as never],
          startCursor: 'tl:1',
          endCursor: 'tl:1',
          hasOlder: false,
          hasNewer: true
        })
    });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();
    const { runs, stop } = observeEvents(store);
    await store.loadMore();
    await settle();
    expect(runs.at(-1)?.map((row) => row.split(':')[0])).toEqual(['m1', 'm2']);
    stop();
    store.dispose();
  });
});

describe('MessagesStore — load errors and current windows', () => {
  const threadPage = (...ids: string[]) => ({
    events: ids.map((id) => threadMessageEvent(id, id === 't1' ? null : 't1') as never),
    startCursor: 'tl:start',
    endCursor: 'tl:end',
    hasOlder: false,
    hasNewer: false
  });

  function threadStore(
    getThreadEvents: RoomTimelineAPI['getThreadEvents'],
    overrides: Partial<RoomTimelineAPI> = {}
  ) {
    const timeline = fakeTimelineAPI({ getThreadEvents, ...overrides });
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1', threadRootEventId: 't1' },
      timeline
    );
    return { store, timeline };
  }

  /** Record every value of `isCurrent` that an observer sees. */
  function observeCurrent(store: MessagesStore) {
    const values: boolean[] = [];
    const stop = effect(() => {
      values.push(store.isCurrent);
    });
    return { values, stop };
  }

  it('is current after the first read succeeds', async () => {
    const { store } = threadStore(vi.fn(async () => threadPage('t1', 'r1')));
    expect(store.isCurrent).toBe(false);
    await settle();
    expect(store.isCurrent).toBe(true);
    expect(store.loadError).toBeNull();
    store.dispose();
  });

  it('keeps the thread root and a new reply while it leaves a historical window', async () => {
    const latest = deferred<EventConnectionPage>();
    const { store } = threadStore(
      vi
        .fn<RoomTimelineAPI['getThreadEvents']>()
        .mockResolvedValueOnce(threadPage('t1', 'r80'))
        .mockReturnValueOnce(latest.promise),
      {
        getThreadEventsAround: vi.fn(async () => ({
          ...threadPage('t1', 'r10'),
          hasNewer: true
        }))
      }
    );
    await settle();
    await store.jumpToMessage('r10');

    const loading = store.jumpToLatest();
    store.ingestEvent(threadMessageEvent('r90', 't1'));
    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r90']);

    // The read started before the reply, so its page does not contain it.
    latest.resolve(threadPage('t1', 'r80'));
    await loading;
    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r80', 'r90']);
    store.dispose();
  });

  it.each([Code.PermissionDenied, Code.NotFound])(
    'drops the thread root when the latest read fails with code %s',
    async (code) => {
      const { store } = threadStore(
        vi
          .fn<RoomTimelineAPI['getThreadEvents']>()
          .mockResolvedValueOnce(threadPage('t1', 'r80'))
          .mockRejectedValueOnce(new ConnectError('', code)),
        {
          getThreadEventsAround: vi.fn(async () => ({
            ...threadPage('t1', 'r10'),
            hasNewer: true
          }))
        }
      );
      await settle();
      await store.jumpToMessage('r10');

      await store.jumpToLatest();
      expect(store.threadEvents).toEqual([]);
      expect(store.loadError).toBeInstanceOf(ConnectError);
      store.dispose();
    }
  );

  it('tracks a historical window independently of a pending jump or reload', async () => {
    const around = deferred<EventConnectionPage>();
    const reload = deferred<EventConnectionPage>();
    const getThreadEvents = vi
      .fn<RoomTimelineAPI['getThreadEvents']>()
      .mockResolvedValueOnce(threadPage('t1', 'latest'))
      .mockResolvedValueOnce(threadPage('latest'))
      .mockReturnValueOnce(reload.promise);
    const { store } = threadStore(getThreadEvents, {
      getThreadEventsAround: vi.fn(() => around.promise)
    });
    await settle();
    const changes: boolean[] = [];
    const stop = effect(() => {
      changes.push(store.needsLatestWindow);
    });
    const jump = store.jumpToMessage('old');
    expect(store.isCurrent).toBe(false);
    expect(store.needsLatestWindow).toBe(false);
    around.resolve({ ...threadPage('t1', 'old'), hasNewer: true });
    await jump;
    expect(store.needsLatestWindow).toBe(true);
    await store.loadNewer();
    expect(store.needsLatestWindow).toBe(false);
    expect(store.canLoadNewer).toBe(true);

    const hydration = store.hydrateRealtimeProjection('cursor', () => true, true);
    expect(store.isCurrent).toBe(false);
    expect(store.isInitialLoading).toBe(false);
    expect(store.needsLatestWindow).toBe(false);
    reload.resolve(threadPage('t1', 'latest', 'new'));
    await hydration;
    expect(store.isCurrent).toBe(true);
    expect(changes).toEqual([false, true, false]);
    stop();
    store.dispose();
  });

  it('reports a failed first read and reads again on restoreLatestWindow', async () => {
    const failure = new Error('offline');
    const getThreadEvents = vi
      .fn<RoomTimelineAPI['getThreadEvents']>()
      .mockRejectedValueOnce(failure)
      .mockResolvedValueOnce(threadPage('t1', 'r1'));
    const error = vi.spyOn(console, 'error').mockImplementation(() => {});
    const { store } = threadStore(getThreadEvents);
    const { values, stop } = observeCurrent(store);
    await settle();

    expect(store.loadError).toBe(failure);
    expect(store.isCurrent).toBe(false);
    expect(store.needsLatestWindow).toBe(true);
    expect(store.isInitialLoading).toBe(false);
    expect(values).not.toContain(true);

    await expect(store.restoreLatestWindow()).resolves.toBe(true);
    expect(store.loadError).toBeNull();
    expect(store.isCurrent).toBe(true);
    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r1']);
    expect(getThreadEvents).toHaveBeenCalledTimes(2);
    stop();
    error.mockRestore();
    store.dispose();
  });

  it('clears a failed read when a jump replaces the window', async () => {
    const error = vi.spyOn(console, 'error').mockImplementation(() => {});
    const { store } = threadStore(vi.fn().mockRejectedValue(new Error('offline')), {
      getThreadEventsAround: vi.fn(async () => threadPage('t1', 'r1'))
    });
    await settle();
    expect(store.loadError).not.toBeNull();

    await expect(store.jumpToMessage('r1')).resolves.toMatchObject({ status: 'loaded' });
    expect(store.loadError).toBeNull();
    expect(store.isCurrent).toBe(true);
    error.mockRestore();
    store.dispose();
  });

  it('reports a missing thread root as a load error', async () => {
    const missing = new ConnectError('missing', Code.NotFound);
    const { store } = threadStore(vi.fn().mockRejectedValue(missing));
    await settle();
    expect(store.loadError).toBe(missing);
    expect(store.isCurrent).toBe(false);
    store.dispose();
  });

  it('is not current while a reconnect reload keeps retained rows visible', async () => {
    const reload = deferred<EventConnectionPage>();
    const getThreadEvents = vi
      .fn<RoomTimelineAPI['getThreadEvents']>()
      .mockResolvedValueOnce(threadPage('t1', 'r1'))
      .mockReturnValueOnce(reload.promise);
    const { store } = threadStore(getThreadEvents);
    await settle();

    const hydrated = store.hydrateRealtimeProjection('cursor', () => true);
    expect(store.isInitialLoading).toBe(false);
    expect(store.events).not.toHaveLength(0);
    expect(store.isCurrent).toBe(false);

    reload.resolve(threadPage('t1', 'r1', 'r2'));
    await expect(hydrated).resolves.toBe(true);
    expect(store.isCurrent).toBe(true);
    store.dispose();
  });

  it('reports a failed reconnect reload instead of an empty, current window', async () => {
    const failure = new Error('offline');
    const getThreadEvents = vi
      .fn<RoomTimelineAPI['getThreadEvents']>()
      .mockResolvedValueOnce(threadPage('t1', 'r1'))
      .mockRejectedValueOnce(failure)
      .mockResolvedValueOnce(threadPage('t1', 'r1', 'r2'));
    const error = vi.spyOn(console, 'error').mockImplementation(() => {});
    const { store } = threadStore(getThreadEvents);
    await settle();
    const { values, stop } = observeCurrent(store);

    store.resetProjectionState();
    await expect(store.hydrateRealtimeProjection('cursor', () => true)).rejects.toBe(failure);
    expect(store.events).toHaveLength(0);
    expect(store.loadError).toBe(failure);
    expect(store.isCurrent).toBe(false);
    expect(values.slice(1)).not.toContain(true);

    await expect(store.restoreLatestWindow()).resolves.toBe(true);
    expect(store.isCurrent).toBe(true);
    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r1', 'r2']);
    stop();
    error.mockRestore();
    store.dispose();
  });

  it('is current again when a reconnect reload succeeds after it failed', async () => {
    const failure = new Error('offline');
    const getThreadEvents = vi
      .fn<RoomTimelineAPI['getThreadEvents']>()
      .mockResolvedValueOnce(threadPage('t1', 'r1'))
      .mockRejectedValueOnce(failure)
      .mockResolvedValueOnce(threadPage('t1', 'r1', 'r2'));
    const error = vi.spyOn(console, 'error').mockImplementation(() => {});
    const { store } = threadStore(getThreadEvents);
    await settle();

    // A later snapshot keeps the retained window and reloads it without a reset.
    await expect(store.hydrateRealtimeProjection('cursor-1', () => true, true)).rejects.toBe(
      failure
    );
    expect(store.isCurrent).toBe(false);
    await expect(store.hydrateRealtimeProjection('cursor-2', () => true, true)).resolves.toBe(true);
    expect(store.loadError).toBeNull();
    expect(store.isCurrent).toBe(true);
    error.mockRestore();
    store.dispose();
  });

  it('is not current after access loss and reports a failed reload after access returns', async () => {
    const failure = new Error('offline');
    const getThreadEvents = vi
      .fn<RoomTimelineAPI['getThreadEvents']>()
      .mockResolvedValueOnce(threadPage('t1', 'r1'))
      .mockRejectedValueOnce(failure);
    const error = vi.spyOn(console, 'error').mockImplementation(() => {});
    const { store } = threadStore(getThreadEvents);
    await settle();
    const { values, stop } = observeCurrent(store);

    store.clearForAccessRevocation();
    expect(store.isCurrent).toBe(false);
    expect(store.loadError).toMatchObject({ code: Code.PermissionDenied });

    store.restoreAfterAccessGrant();
    expect(store.isCurrent).toBe(false);
    await settle();
    expect(store.loadError).toBe(failure);
    expect(store.isCurrent).toBe(false);
    expect(values.slice(1)).not.toContain(true);
    stop();
    error.mockRestore();
    store.dispose();
  });

  it('a window refresh waits for a pending first read', async () => {
    const first = deferred<EventConnectionPage>();
    const getThreadEventsAround = vi
      .fn<RoomTimelineAPI['getThreadEventsAround']>()
      .mockRejectedValue(new ConnectError('missing', Code.NotFound));
    const { store } = threadStore(vi.fn().mockReturnValueOnce(first.promise), {
      getThreadEventsAround
    });
    const refreshed = store.refreshCurrentWindow('join-event');
    await settle();
    expect(store.isCurrent).toBe(false);
    expect(store.isInitialLoading).toBe(true);
    expect(getThreadEventsAround).not.toHaveBeenCalled();

    first.resolve(threadPage('t1', 'r1'));
    await refreshed;
    expect(getThreadEventsAround).toHaveBeenCalledOnce();
    expect(store.isCurrent).toBe(true);
    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r1']);
    store.dispose();
  });

  it('a failed window refresh after the first read keeps the window current', async () => {
    const first = deferred<EventConnectionPage>();
    const error = vi.spyOn(console, 'error').mockImplementation(() => {});
    const { store } = threadStore(vi.fn().mockReturnValueOnce(first.promise), {
      getThreadEventsAround: vi.fn().mockRejectedValue(new Error('offline'))
    });
    const refreshed = store.refreshCurrentWindow('t1');
    first.resolve(threadPage('t1', 'r1'));
    await refreshed;
    expect(store.isCurrent).toBe(true);
    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r1']);
    error.mockRestore();
    store.dispose();
  });

  it('a window refresh does not supersede a reconnect reload', async () => {
    const reload = deferred<EventConnectionPage>();
    const getThreadEvents = vi
      .fn<RoomTimelineAPI['getThreadEvents']>()
      .mockResolvedValueOnce(threadPage('t1', 'r1'))
      .mockReturnValueOnce(reload.promise)
      .mockResolvedValue(threadPage('t1', 'r1', 'r2'));
    const { store } = threadStore(getThreadEvents);
    await settle();

    store.resetProjectionState();
    const hydrated = store.hydrateRealtimeProjection('cursor', () => true);
    const refreshed = store.refreshCurrentWindow(null, false, 'later-cursor');
    await settle();
    expect(store.isCurrent).toBe(false);
    expect(getThreadEvents).toHaveBeenCalledTimes(2);

    reload.resolve(threadPage('t1', 'r1'));
    await expect(hydrated).resolves.toBe(true);
    await refreshed;
    // Each read keeps its own cursor requirement.
    expect(getThreadEvents).toHaveBeenLastCalledWith(
      expect.objectContaining({ minimumCursor: 'later-cursor' })
    );
    expect(store.isCurrent).toBe(true);
    expect(store.threadEvents.map((event) => event.id)).toEqual(['t1', 'r1', 'r2']);
    store.dispose();
  });

  it('skips a window refresh while a reset waits for its reload', async () => {
    const getThreadEvents = vi
      .fn<RoomTimelineAPI['getThreadEvents']>()
      .mockResolvedValue(threadPage('t1', 'r1'));
    const { store } = threadStore(getThreadEvents);
    await settle();

    store.resetProjectionState();
    await expect(store.refreshCurrentWindow(null)).resolves.toMatchObject({ refreshed: false });
    expect(getThreadEvents).toHaveBeenCalledOnce();
    expect(store.isCurrent).toBe(false);
    store.dispose();
  });

  it('skips a window refresh when the pending read result is rejected', async () => {
    const getThreadEvents = vi
      .fn<RoomTimelineAPI['getThreadEvents']>()
      .mockResolvedValue(threadPage('t1', 'r1'));
    const { store } = threadStore(getThreadEvents);
    await settle();

    store.resetProjectionState();
    const hydrated = store.hydrateRealtimeProjection('cursor', () => false);
    await expect(store.refreshCurrentWindow(null)).resolves.toMatchObject({ refreshed: false });
    await expect(hydrated).resolves.toBe(false);
    expect(getThreadEvents).toHaveBeenCalledTimes(2);
    expect(store.isCurrent).toBe(false);
    store.dispose();
  });

  it('is disposed and never current after dispose', async () => {
    const { store } = threadStore(vi.fn(async () => threadPage('t1')));
    await settle();
    expect(store.isDisposed).toBe(false);
    store.dispose();
    expect(store.isDisposed).toBe(true);
    expect(store.isCurrent).toBe(false);
  });
});

describe('MessagesStore — following window trim', () => {
  const threshold = FOLLOWING_WINDOW_TRIM_THRESHOLD;
  const retained = FOLLOWING_WINDOW_RETAINED;
  /** The first message that a trim after `threshold + 1` messages keeps. */
  const firstKept = threshold + 2 - retained;

  const message = (n: number, inReplyTo: string | null = null) => {
    const row = threadMessageEvent(`m${n}`);
    return { ...row, event: { ...row.event, inReplyTo } } as unknown as TimelineEventView;
  };
  const ids = (events: readonly TimelineEventView[]) => events.map((event) => event.id);

  async function followingStore(overrides: Partial<RoomTimelineAPI> = {}) {
    const timeline = fakeTimelineAPI(overrides);
    const store = new MessagesStore(
      new FakeQueryClient() as unknown as ServerConnection,
      () => null,
      { roomId: 'room-1' },
      timeline
    );
    await settle();
    return { store, timeline };
  }

  function ingest(store: MessagesStore, from: number, to: number) {
    for (let n = from; n <= to; n++) store.ingestEvent(message(n));
  }

  it('drops the oldest rows when a following window grows past the threshold', async () => {
    const { store } = await followingStore();
    ingest(store, 1, threshold);
    expect(store.events).toHaveLength(threshold);
    expect(store.hasReachedStart).toBe(true);

    ingest(store, threshold + 1, threshold + 1);
    expect(store.events).toHaveLength(retained);
    expect(store.events[0]?.id).toBe(`m${firstKept}`);
    expect(store.hasReachedStart).toBe(false);
    store.dispose();
  });

  it('clears the error of an older page when a trim moves that edge', async () => {
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {});
    const { store } = await followingStore({
      getRoomEvents: vi
        .fn<RoomTimelineAPI['getRoomEvents']>()
        .mockResolvedValueOnce({
          ...pageFromEvent(message(1)),
          startCursor: 'before-m1',
          hasOlder: true
        })
        .mockRejectedValue(new ConnectError('offline', Code.Unavailable))
    });
    await store.loadMore();
    expect(store.olderPageError).not.toBeNull();
    ingest(store, 2, threshold);
    expect(store.olderPageError).not.toBeNull();
    ingest(store, threshold + 1, threshold + 1);
    expect(store.events).toHaveLength(retained);
    expect(store.olderPageError).toBeNull();
    store.dispose();
    consoleError.mockRestore();
  });

  it('keeps every row while the view shows older events', async () => {
    const { store } = await followingStore();
    ingest(store, 1, 10);
    expect(store.setAnchor('m5')).toBe(true);
    ingest(store, 11, threshold + 1);
    expect(store.events).toHaveLength(threshold + 1);
    store.dispose();
  });

  it('keeps dropped reply targets as previews', async () => {
    const { store, timeline } = await followingStore();
    ingest(store, 1, threshold);
    store.ingestEvent(message(threshold + 1, 'm1'));
    expect(store.events.some((event) => event.id === 'm1')).toBe(false);
    expect(store.getEventById('m1')?.id).toBe('m1');
    expect(store.ensureEvent('m1')).toBeUndefined();
    expect(timeline.getMessage).not.toHaveBeenCalled();
    store.dispose();
  });

  it('reads around the oldest kept message, then pages with that cursor', async () => {
    const around = vi.fn<RoomTimelineAPI['getRoomEventsAround']>(async () => ({
      events: [firstKept - 2, firstKept - 1, firstKept, firstKept + 1].map((n) => message(n)),
      startCursor: 'cursor:older',
      endCursor: null,
      hasOlder: true,
      hasNewer: true
    }));
    const { store, timeline } = await followingStore({ getRoomEventsAround: around });
    ingest(store, 1, threshold + 1);

    await store.loadMore();
    expect(around).toHaveBeenCalledWith(expect.objectContaining({ eventId: `m${firstKept}` }));
    expect(ids(store.events.slice(0, 3))).toEqual([
      `m${firstKept - 2}`,
      `m${firstKept - 1}`,
      `m${firstKept}`
    ]);
    expect(store.events).toHaveLength(retained + 2);
    expect(store.hasReachedStart).toBe(false);

    await store.loadMore();
    expect(around).toHaveBeenCalledOnce();
    expect(timeline.getRoomEvents).toHaveBeenLastCalledWith(
      expect.objectContaining({ before: 'cursor:older' })
    );
    store.dispose();
  });

  it('anchors on the next kept message when the oldest one is gone', async () => {
    const around = vi
      .fn<RoomTimelineAPI['getRoomEventsAround']>()
      .mockRejectedValueOnce(new ConnectError('gone', Code.NotFound))
      .mockResolvedValueOnce({
        events: [message(firstKept - 1), message(firstKept + 1)],
        startCursor: 'cursor:older',
        endCursor: null,
        hasOlder: false,
        hasNewer: true
      });
    const { store } = await followingStore({ getRoomEventsAround: around });
    ingest(store, 1, threshold + 1);

    await store.loadMore();
    expect(around).toHaveBeenNthCalledWith(
      2,
      expect.objectContaining({ eventId: `m${firstKept + 1}` })
    );
    expect(store.events[0]?.id).toBe(`m${firstKept - 1}`);
    expect(store.hasReachedStart).toBe(true);
    store.dispose();
  });

  it('forgets the trim when a reset replaces the window', async () => {
    const { store, timeline } = await followingStore();
    ingest(store, 1, threshold + 1);
    vi.mocked(timeline.getRoomEvents).mockResolvedValueOnce({
      events: [message(900)],
      startCursor: 'cursor:latest',
      endCursor: null,
      hasOlder: true,
      hasNewer: false
    });
    await store.hydrateRealtimeProjection('cursor', () => true, true);
    await settle();
    await store.loadMore();
    expect(timeline.getRoomEventsAround).not.toHaveBeenCalled();
    store.dispose();
  });
});
