import { beforeEach, describe, expect, it, vi } from 'vitest';
import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';

const mocks = vi.hoisted(() => ({
  goto: vi.fn().mockResolvedValue(undefined),
  toastError: vi.fn()
}));

vi.mock('$app/navigation', () => ({ goto: mocks.goto }));
vi.mock('$lib/navigation/conversationPath', () => ({
  conversationPath: (serverId: string, roomId: string) => `/chat/${serverId}/${roomId}`
}));
vi.mock('$lib/state/appUi.svelte', () => ({ getRoomSidebarPresentation: () => 'desktop' }));
vi.mock('$lib/state/servers/voiceCall.svelte', () => ({
  getVoiceCallJoinErrorMessage: () => 'join failed'
}));
vi.mock(
  '$lib/state/servers/serverUi',
  async () => (await import('$lib/test-utils/serverUiMock')).serverUiIsStore
);
vi.mock('$lib/ui/toast', () => ({ toast: { error: mocks.toastError } }));

import {
  joinActiveRoomCall,
  joinCallAfterRoomMembership,
  openAndJoinRoomCall,
  openCallRoom
} from './joinRoomCall';

/** A scope whose store also serves as its `serverUi` state. */
function createScope(options: {
  livekitUrl?: string | null;
  active?: boolean;
  join?: boolean;
  start?: boolean;
}) {
  const updates = new Set<() => void>();
  const room = { room: { format: RoomFormat.CALL }, viewerState: { isMember: false } };
  const store = {
    projection: { rooms: new Map([['room-1', room]]) },
    onUpdate(listener: () => void) {
      updates.add(listener);
      return () => updates.delete(listener);
    },
    serverInfo: { livekitUrl: options.livekitUrl === undefined ? 'wss://lk' : options.livekitUrl },
    activeCallRooms: { has: vi.fn(() => options.active ?? true) },
    voiceCall: {
      canAutoJoin: true,
      join: vi.fn().mockResolvedValue(undefined),
      permissionsFor: vi.fn(() => ({ join: options.join ?? true, start: options.start ?? false }))
    },
    handleVoiceCallJoinFailed: vi.fn()
  };
  const scope = { serverId: 'server-1', store, isCurrent: vi.fn(() => true) };
  return {
    store,
    room,
    updates,
    isCurrent: scope.isCurrent,
    scope: scope as unknown as Parameters<typeof joinActiveRoomCall>[0]
  };
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe('joinActiveRoomCall', () => {
  it('joins the active call of the room', async () => {
    const { scope, store } = createScope({});

    await joinActiveRoomCall(scope, 'room-1');

    expect(store.voiceCall.join).toHaveBeenCalledWith('wss://lk', 'room-1', 'explicit');
  });

  it.each([
    ['the room has no active call', { active: false }],
    ['the viewer cannot join calls', { join: false }],
    ['the server has no LiveKit', { livekitUrl: null }]
  ])('does not join when %s', async (_reason, options) => {
    const { scope, store } = createScope(options);

    await joinActiveRoomCall(scope, 'room-1');

    expect(store.voiceCall.join).not.toHaveBeenCalled();
  });

  it('reports a failed join and removes the optimistic participant', async () => {
    const { scope, store } = createScope({});
    store.voiceCall.join.mockRejectedValue(new Error('no signal'));

    await joinActiveRoomCall(scope, 'room-1');

    expect(store.handleVoiceCallJoinFailed).toHaveBeenCalledWith('room-1');
    expect(mocks.toastError).toHaveBeenCalledWith('join failed');
  });

  it('stays silent when the join fails after the scope ended', async () => {
    const { scope, store, isCurrent } = createScope({});
    store.voiceCall.join.mockRejectedValue(new Error('no signal'));
    isCurrent.mockReturnValue(false);

    await joinActiveRoomCall(scope, 'room-1');

    expect(store.handleVoiceCallJoinFailed).not.toHaveBeenCalled();
    expect(mocks.toastError).not.toHaveBeenCalled();
  });
});

describe('openAndJoinRoomCall', () => {
  it('opens the room with its call panel and joins the call', async () => {
    const { scope, store } = createScope({});
    const appUi = { requestRoomSidebarPanel: vi.fn() };

    await openAndJoinRoomCall(scope, appUi, 'room-1');

    expect(appUi.requestRoomSidebarPanel).toHaveBeenCalledWith(
      'server-1',
      'room-1',
      'call',
      'desktop'
    );
    expect(mocks.goto).toHaveBeenCalledWith('/chat/server-1/room-1');
    expect(store.voiceCall.join).toHaveBeenCalledWith('wss://lk', 'room-1', 'explicit');
  });

  it('opens the room with its call panel when the viewer cannot join', async () => {
    const { scope, store } = createScope({ join: false });
    const appUi = { requestRoomSidebarPanel: vi.fn() };

    await openAndJoinRoomCall(scope, appUi, 'room-1');

    expect(appUi.requestRoomSidebarPanel).toHaveBeenCalled();
    expect(mocks.goto).toHaveBeenCalledWith('/chat/server-1/room-1');
    expect(store.voiceCall.join).not.toHaveBeenCalled();
  });
});

describe('openCallRoom', () => {
  it.each([
    { active: true, start: false },
    { active: false, start: true }
  ])('enters a call room muted when admission is available (%o)', async (options) => {
    const { scope, store } = createScope(options);

    await openCallRoom(scope, 'room-1');

    expect(store.voiceCall.join).toHaveBeenCalledWith('wss://lk', 'room-1', 'automatic');
    expect(mocks.goto).toHaveBeenCalledWith('/chat/server-1/room-1');
  });

  it.each([{ active: false, start: false }, { join: false, start: true }, { livekitUrl: null }])(
    'opens the room without connecting when admission is unavailable (%o)',
    async (options) => {
      const { scope, store } = createScope(options);

      await openCallRoom(scope, 'room-1');

      expect(store.voiceCall.join).not.toHaveBeenCalled();
      expect(mocks.goto).toHaveBeenCalledWith('/chat/server-1/room-1');
    }
  );
});

describe('joinCallAfterRoomMembership', () => {
  it('joins muted after membership reaches the projection', async () => {
    const { scope, store, room, updates } = createScope({ active: false, start: true });

    const joined = joinCallAfterRoomMembership(scope, 'room-1');
    expect(store.voiceCall.join).not.toHaveBeenCalled();

    room.viewerState.isMember = true;
    for (const update of updates) update();
    await joined;

    expect(store.voiceCall.join).toHaveBeenCalledExactlyOnceWith('wss://lk', 'room-1', 'automatic');
    expect(mocks.goto).not.toHaveBeenCalled();
    expect(updates.size).toBe(0);
  });

  it('waits for the active call when the new member has only join permission', async () => {
    const { scope, store, room, updates } = createScope({ active: false, start: false });
    const joined = joinCallAfterRoomMembership(scope, 'room-1');
    room.viewerState.isMember = true;
    for (const update of updates) update();
    expect(store.voiceCall.join).not.toHaveBeenCalled();

    store.activeCallRooms.has.mockReturnValue(true);
    for (const update of updates) update();
    await joined;

    expect(store.voiceCall.join).toHaveBeenCalledOnce();
    expect(updates.size).toBe(0);
  });

  it('drops the join if the viewer navigates away while membership is pending', async () => {
    const { scope, store, room, updates, isCurrent } = createScope({ start: true });
    const joined = joinCallAfterRoomMembership(scope, 'room-1');

    isCurrent.mockReturnValue(false);
    room.viewerState.isMember = true;
    for (const update of updates) update();
    await joined;

    expect(store.voiceCall.join).not.toHaveBeenCalled();
    expect(updates.size).toBe(0);
  });

  it('keeps a call that started while membership was pending', async () => {
    const { scope, store, room, updates } = createScope({ start: true });
    const joined = joinCallAfterRoomMembership(scope, 'room-1');

    store.voiceCall.canAutoJoin = false;
    room.viewerState.isMember = true;
    for (const update of updates) update();
    await joined;

    expect(store.voiceCall.join).not.toHaveBeenCalled();
    expect(updates.size).toBe(0);
  });
});
