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
