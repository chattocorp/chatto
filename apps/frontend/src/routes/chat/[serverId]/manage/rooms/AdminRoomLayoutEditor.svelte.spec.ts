import { Code, ConnectError } from '@connectrpc/connect';
import { toast } from '$lib/ui/toast';
import { it, expect, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { AdminRoomLayoutStore } from '$lib/state/server/adminRoomLayout';
import type { AdminRoomLayoutAPI } from '$lib/api/adminRoomLayout';
import Editor from './AdminRoomLayoutEditor.svelte';

it('links to group layouts and saves a relative group move', async () => {
  await loadLocaleMessages('en-GB');
  const groups = ['Lobby', 'Team'].map((id) => ({
    id,
    name: id,
    rooms: [],
    items: [],
    canCreateRoom: true
  }));
  const moveRoomGroup = vi.fn().mockResolvedValue([...groups].reverse());
  const layout = new AdminRoomLayoutStore({ moveRoomGroup } as unknown as AdminRoomLayoutAPI);
  layout.groups = groups;
  layout.initialized = true;
  const { getByRole } = render(Editor, { layout, serverSegment: '-' });
  await expect
    .element(getByRole('link', { name: 'Lobby' }))
    .toHaveAttribute('href', '/chat/-/manage/room-groups/Lobby/layout');
  await getByRole('button', { name: 'Actions for Lobby' }).click();
  await getByRole('menuitem', { name: 'Move down' }).click();
  expect(moveRoomGroup).toHaveBeenCalledWith({ groupId: 'Lobby', beforeGroupId: undefined });
});

it('explains a nonempty group rejection even when the last snapshot looked empty', async () => {
  await loadLocaleMessages('en-GB');
  const error = vi.spyOn(toast, 'error').mockReturnValue('error');
  const pending = Promise.withResolvers<void>();
  const deleteRoomGroup = vi.fn().mockReturnValue(pending.promise);
  const layout = new AdminRoomLayoutStore({ deleteRoomGroup } as unknown as AdminRoomLayoutAPI);
  layout.initialized = true;
  layout.groups = [{ id: 'team', name: 'Team', items: [], rooms: [], canCreateRoom: true }];
  const view = render(Editor, { layout, serverSegment: '-' });
  await view.getByRole('button', { name: 'Actions for Team' }).click();
  await view.getByRole('menuitem', { name: 'Delete group' }).click();
  const action = view.getByRole('button', { name: 'Delete group' });
  await action.click();
  await expect.element(action).toBeDisabled();
  pending.reject(new ConnectError('nonempty', Code.FailedPrecondition));
  await expect.element(action).toHaveFocus();
  expect(error).toHaveBeenCalledWith(expect.stringContaining('may not be visible to you'));
  error.mockRestore();
});

it('retries the initial load from the shared load error state', async () => {
  await loadLocaleMessages('en-GB');
  const listRoomGroups = vi
    .fn()
    .mockResolvedValue([{ id: 'team', name: 'Team', items: [], rooms: [] }]);
  const layout = new AdminRoomLayoutStore({ listRoomGroups } as unknown as AdminRoomLayoutAPI);
  layout.error = new Error('offline');
  const view = render(Editor, { layout, serverSegment: '-' });
  await view.getByRole('alert').getByRole('button', { name: 'Try Again' }).click();
  await expect.element(view.getByRole('link', { name: 'Team' })).toBeVisible();
  expect(listRoomGroups).toHaveBeenCalledOnce();
});
