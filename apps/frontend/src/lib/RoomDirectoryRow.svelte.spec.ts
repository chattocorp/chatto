import '../app.css';
import { expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { RoomDirectoryStore } from '$lib/state/server/roomDirectory';
import RoomDirectoryRow from './RoomDirectoryRow.svelte';

it('does not reclaim focus if the viewer moved on while Leave was pending', async () => {
  const leave = Promise.withResolvers<boolean>();
  const directory = new RoomDirectoryStore(
    { rooms: [], roomGroups: [], isInitialLoading: false, isRoomMember: () => true },
    { listRoomMembers: vi.fn() },
    { joinRoom: vi.fn(), leaveRoom: () => leave.promise, joinGroup: vi.fn() }
  );
  const focusFallback = vi.fn();
  const { getByRole, container } = render(RoomDirectoryRow, {
    directory,
    serverSegment: '-',
    room: {
      id: 'design',
      name: 'design',
      archived: false,
      isUniversal: false,
      viewerCanJoinRoom: true
    },
    focusFallback
  });
  const next = document.createElement('button');
  next.textContent = 'Next';
  container.append(next);

  await getByRole('button', { name: 'Joined: leave design' }).click();
  await getByRole('button', { name: 'Leave room' }).click();
  await expect.element(getByRole('dialog')).not.toBeInTheDocument();
  next.focus();
  leave.resolve(true);

  await expect.element(getByRole('button', { name: 'Join design' })).toBeVisible();
  await expect.element(next).toHaveFocus();
  expect(focusFallback).not.toHaveBeenCalled();
});
