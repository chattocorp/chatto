import { Code, ConnectError } from '@connectrpc/connect';
import { toast } from '$lib/ui/toast';
import { afterEach, beforeEach, it, expect, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { loadLocaleMessages } from '$lib/i18n/messages';
import type { AdminRoomLayout } from '$lib/query/adminRoomLayout.svelte';
import type { AdminRoomGroup, AdminRoomLayoutAPI } from '$lib/api/adminRoomLayout';
import { adminQueryKeys } from '$lib/query/admin';
import { queryClient } from '$lib/query/client';
import {
  queryCaches,
  removeRegisteredServerQueries,
  refreshRegisteredServerQueries
} from '$lib/query/cacheRegistry';
import { createTestServerScope } from '$lib/test-utils/serverScope.svelte';
import Editor from './AdminRoomLayoutTest.svelte';

const groups: AdminRoomGroup[] = ['Lobby', 'Team'].map((id) => ({
  id,
  name: id,
  rooms: [],
  items: [],
  canCreateRoom: true
}));

beforeEach(async () => {
  await loadLocaleMessages('en-GB');
  queryClient.clear();
});
afterEach(() => {
  queryClient.clear();
  vi.restoreAllMocks();
});

async function mount(api: Partial<AdminRoomLayoutAPI> = {}) {
  const listRoomGroups = vi.fn().mockResolvedValue(groups);
  const fixture = createTestServerScope({
    permissions: { canManageRooms: true },
    api: { listRoomGroups, ...api }
  });
  let layout!: AdminRoomLayout;
  const view = await render(Editor, {
    scope: fixture.scope,
    ready: (value) => {
      layout = value;
    }
  });
  return { view, layout, fixture, key: adminQueryKeys.roomGroups(fixture.scope), listRoomGroups };
}

it('links to group layouts and saves a relative group move', async () => {
  const moveRoomGroup = vi.fn().mockResolvedValue([...groups].reverse());
  const { view, key } = await mount({ moveRoomGroup });
  await expect
    .element(view.getByRole('link', { name: 'Lobby' }))
    .toHaveAttribute('href', '/chat/-/manage/room-groups/Lobby/layout');
  await view.getByRole('button', { name: 'Actions for Lobby' }).click();
  await view.getByRole('menuitem', { name: 'Move down' }).click();
  expect(moveRoomGroup).toHaveBeenCalledWith({ groupId: 'Lobby', beforeGroupId: undefined });
  expect(queryClient.getQueryData(key)).toEqual([...groups].reverse());
});

it('explains a nonempty group rejection even when the last snapshot looked empty', async () => {
  const error = vi.spyOn(toast, 'error').mockReturnValue('error');
  const pending = Promise.withResolvers<void>();
  const { view } = await mount({ deleteRoomGroup: vi.fn().mockReturnValue(pending.promise) });
  await view.getByRole('button', { name: 'Actions for Team' }).click();
  await view.getByRole('menuitem', { name: 'Delete group' }).click();
  const action = view.getByRole('button', { name: 'Delete group' });
  await action.click();
  await expect.element(action).toBeDisabled();
  pending.reject(new ConnectError('nonempty', Code.FailedPrecondition));
  await expect.element(action).toHaveFocus();
  expect(error).toHaveBeenCalledWith(expect.stringContaining('may not be visible to you'));
});

it('retries a failed initial query from the editor', async () => {
  const listRoomGroups = vi
    .fn()
    .mockRejectedValueOnce(new ConnectError('offline', Code.FailedPrecondition))
    .mockResolvedValue(groups);
  const { view } = await mount({ listRoomGroups });
  await view.getByRole('alert').getByRole('button', { name: 'Try again' }).click();
  await expect.element(view.getByRole('link', { name: 'Team' })).toBeVisible();
  expect(listRoomGroups).toHaveBeenCalledTimes(2);
});

it('keeps archived rooms in the management snapshot and counts', async () => {
  const archived = { id: 'archive', name: 'Archive', archived: true };
  const data = [
    {
      ...groups[0],
      rooms: [archived],
      items: [{ id: 'room:archive', kind: 'room', room: archived }]
    }
  ];
  const { view, key } = await mount({ listRoomGroups: vi.fn().mockResolvedValue(data) });
  await expect.element(view.getByText('1 archived')).toBeVisible();
  expect(queryClient.getQueryData(key)).toEqual(data);
});

it.each(['layout', 'groups'])(
  'cancels a stale first read after a realtime %s update',
  async (update) => {
    const first = Promise.withResolvers<AdminRoomGroup[]>();
    const listRoomGroups = vi.fn().mockReturnValueOnce(first.promise).mockResolvedValue(groups);
    const { view, fixture, key } = await mount({ listRoomGroups });
    await vi.waitFor(() => expect(listRoomGroups).toHaveBeenCalledOnce());
    const signal = listRoomGroups.mock.calls[0][0].signal;
    if (update === 'layout') queryCaches.server?.refreshRoomLayouts(fixture.serverId);
    else queryCaches.server?.reconcileAdminRoomGroups(fixture.serverId, ['Lobby', 'Team']);
    await expect.element(view.getByRole('link', { name: 'Lobby' })).toBeVisible();
    first.resolve([]);
    expect(signal.aborted).toBe(true);
    expect(queryClient.getQueryData(key)).toEqual(groups);
  }
);

it('fences a late move after private data is removed', async () => {
  const move = Promise.withResolvers<AdminRoomGroup[]>();
  const { view, layout, fixture, key } = await mount({
    moveRoomGroup: vi.fn().mockReturnValue(move.promise)
  });
  await expect.element(view.getByRole('link', { name: 'Lobby' })).toBeVisible();
  const saving = layout.move('Lobby');
  removeRegisteredServerQueries(fixture.serverId);
  move.resolve([...groups].reverse());
  await saving;
  expect(queryClient.getQueryData(key)).toBeUndefined();
});

it('waits for the replacing event read before completing a create', async () => {
  const first = Promise.withResolvers<AdminRoomGroup[]>();
  const latest = Promise.withResolvers<AdminRoomGroup[]>();
  const listRoomGroups = vi
    .fn()
    .mockResolvedValueOnce(groups)
    .mockReturnValueOnce(first.promise)
    .mockReturnValueOnce(latest.promise);
  const { view, layout, fixture } = await mount({
    listRoomGroups,
    createRoomGroup: vi.fn().mockResolvedValue(groups[1])
  });
  await expect.element(view.getByRole('link', { name: 'Lobby' })).toBeVisible();
  const complete = vi.fn();
  const saving = layout.createGroup('Team').then(complete);
  await vi.waitFor(() => expect(listRoomGroups).toHaveBeenCalledTimes(2));
  queryCaches.server?.refreshRoomLayouts(fixture.serverId);
  await vi.waitFor(() => expect(listRoomGroups).toHaveBeenCalledTimes(3));
  first.resolve([]);
  expect(complete).not.toHaveBeenCalled();
  latest.resolve(groups);
  await saving;
  expect(layout.groups).toEqual(groups);
  expect(complete).toHaveBeenCalledWith(groups[1]);
});

it('clears the snapshot when a permission recheck fails', async () => {
  const listRoomGroups = vi
    .fn()
    .mockResolvedValueOnce(groups)
    .mockRejectedValue(new ConnectError('denied', Code.PermissionDenied));
  const { view, fixture, layout } = await mount({ listRoomGroups });
  await expect.element(view.getByRole('link', { name: 'Lobby' })).toBeVisible();
  await refreshRegisteredServerQueries(fixture.serverId);
  await expect.element(view.getByRole('link', { name: 'Lobby' })).not.toBeInTheDocument();
  expect(layout.groups).toEqual([]);
});

it('lets accepted queued moves save after unmount without restoring removed cache data', async () => {
  const first = Promise.withResolvers<AdminRoomGroup[]>();
  const second = Promise.withResolvers<AdminRoomGroup[]>();
  const moveRoomGroup = vi
    .fn()
    .mockReturnValueOnce(first.promise)
    .mockReturnValueOnce(second.promise);
  const { view, layout, fixture, key } = await mount({ moveRoomGroup });
  await expect.element(view.getByRole('link', { name: 'Lobby' })).toBeVisible();
  const queued = layout.move('Lobby').then(() => layout.move('Team'));
  await view.unmount();
  first.resolve(groups);
  await vi.waitFor(() => expect(moveRoomGroup).toHaveBeenCalledTimes(2));
  removeRegisteredServerQueries(fixture.serverId);
  second.resolve(groups);
  await queued;
  expect(queryClient.getQueryData(key)).toBeUndefined();
});

it.each([false, true])(
  'retains cached groups on an ordinary failed refresh but clears a failed permission recheck: %s',
  async (reauthorize) => {
    const listRoomGroups = vi
      .fn()
      .mockResolvedValueOnce(groups)
      .mockRejectedValue(new ConnectError('offline', Code.FailedPrecondition));
    const { view, layout, fixture } = await mount({ listRoomGroups });
    await expect.element(view.getByRole('link', { name: 'Lobby' })).toBeVisible();
    if (reauthorize) await refreshRegisteredServerQueries(fixture.serverId);
    else await layout.refresh();
    await vi.waitFor(() => expect(layout.error).not.toBeNull());
    expect(layout.groups).toEqual(reauthorize ? [] : groups);
  }
);
