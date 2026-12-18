import { Timestamp } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { RoomInvitationService } from '@chatto/api-types/api/v1/room_invitations_connect';
import { UserService } from '@chatto/api-types/api/v1/user_service_connect';
import { afterEach, expect, it, vi } from 'vitest';
import { REALTIME_MINIMUM_CURSOR_HEADER, type ConnectAPIConfig } from '../api/connect.js';
import type { ServerConnection } from '../server/serverConnection.js';
import { resetUserStoresForTests } from '../server/users.js';
import { fakeServer, mockService, receivedContext } from '../testing/fakeServer.js';
import { PendingInviteesStore } from './pendingInvitees.js';

function fixture() {
  const invitations = mockService(RoomInvitationService);
  const users = mockService(UserService);
  users.batchGetUsers.mockImplementation(({ userIds }) => ({
    users: userIds.map((id) => ({ user: { id, login: id, displayName: id } }))
  }));
  const config = fakeServer(
    (router) => router.service(RoomInvitationService, invitations).service(UserService, users),
    { serverId: 'test' }
  );
  const connection = {
    getAPI: <T>(factory: (config: ConnectAPIConfig) => T) => factory(config)
  } as ServerConnection;
  const store = new PendingInviteesStore(connection, 'test', 'room');
  return { store, list: invitations.listPendingInvitees, users };
}

function row(recipientId: string, ms = 1000) {
  return { recipientId, expiresAt: Timestamp.fromDate(new Date(Date.now() + ms)) };
}

afterEach(() => {
  resetUserStoresForTests();
  vi.useRealTimers();
});

it('loads every page and the shared profiles, expires exactly on time and checks again on wake', async () => {
  vi.useFakeTimers();
  const { store, list, users } = fixture();
  const rows = [row('early'), row('later', 2000)];
  list.mockImplementation(({ page }) => ({
    invitees: [rows[page?.offset ?? 0]],
    page: { hasMore: !page?.offset }
  }));
  const release = store.retain();
  await vi.advanceTimersByTimeAsync(0);
  expect(store.filtered().map((user) => user.id)).toEqual(['early', 'later']);
  expect(users.batchGetUsers).toHaveBeenCalledTimes(2);
  await vi.advanceTimersByTimeAsync(999);
  expect(store.filtered()).toHaveLength(2);
  await vi.advanceTimersByTimeAsync(1);
  expect(store.filtered().map((user) => user.id)).toEqual(['later']);
  vi.setSystemTime(Date.now() + 1000);
  document.dispatchEvent(new Event('visibilitychange'));
  expect(store.filtered()).toEqual([]);
  await vi.advanceTimersByTimeAsync(0);
  expect(list).toHaveBeenCalledTimes(4);
  expect(store.filtered()).toEqual([]);
  release();
});

it('fences old reads on reset and loss of membership and stops on last release', async () => {
  vi.useFakeTimers();
  const { store, list } = fixture();
  let resolve!: () => void;
  list.mockImplementationOnce(
    () =>
      new Promise((done) => {
        resolve = () => done({ invitees: [row('old')] });
      })
  );
  const release = store.retain();
  const second = store.retain();
  await vi.advanceTimersByTimeAsync(0);
  store.reset();
  list.mockReturnValue({ invitees: [row('new')] });
  store.invalidate('caught-up');
  await vi.advanceTimersByTimeAsync(0);
  resolve();
  await vi.advanceTimersByTimeAsync(0);
  expect(store.filtered().map((user) => user.id)).toEqual(['new']);
  expect(receivedContext(list, 1)?.requestHeader.get(REALTIME_MINIMUM_CURSOR_HEADER)).toBe(
    'caught-up'
  );
  store.reset(true);
  store.invalidate('stale');
  expect(store.filtered()).toEqual([]);
  expect(list).toHaveBeenCalledTimes(2);
  store.restoreAccess();
  await vi.advanceTimersByTimeAsync(0);
  release();
  release();
  expect(store.filtered()).toHaveLength(1);
  second();
  expect(store.filtered()).toEqual([]);
  expect(vi.getTimerCount()).toBe(0);
});

it.each([Code.Unimplemented, Code.PermissionDenied, Code.NotFound])(
  'hides unsupported or inaccessible lists (%s)',
  async (code) => {
    const { store, list } = fixture();
    list.mockReturnValueOnce({ invitees: [row('target', 60000)] });
    const release = store.retain();
    await vi.waitFor(() => expect(store.filtered()).toHaveLength(1));
    list.mockImplementation(() => {
      throw new ConnectError('Unavailable', code);
    });
    store.invalidate();
    await vi.waitFor(() => expect(store.filtered()).toEqual([]));
    expect(store.error).toBeNull();
    release();
  }
);
