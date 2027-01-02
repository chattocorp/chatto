import '../../../app.css';
import { describe, it, expect } from 'vitest';
import { page, userEvent } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import type { RoomsListItem } from '$lib/state/servers/navigation';
import { previewDirectory, previewRoom as room } from '$lib/test-utils/roomDirectory';
import ServerOverviewRooms from './ServerOverviewRooms.svelte';

const invite = {
  id: 'i',
  senderId: 's',
  expiresAt: new Date('2099-01-01'),
  viewerCanAccept: true
};

async function preview(rooms: RoomsListItem[], isInitialLoading = false) {
  const directory = previewDirectory(rooms, isInitialLoading);
  return { directory, ...(await render(ServerOverviewRooms, { directory, serverSegment: '-' })) };
}

describe('ServerOverviewRooms', () => {
  it('shows loading instead of empty copy', async () => {
    const { getByRole } = await preview([], true);
    await expect.element(getByRole('status')).toBeVisible();
    await expect.element(page.getByText('No rooms in this server yet.')).not.toBeInTheDocument();
  });

  it('aligns the header link with the row action in both directions', async () => {
    const { container, getByRole } = await preview([room('design')]);
    const link = getByRole('link', { name: 'Show all rooms' }).element();
    const join = getByRole('button', { name: 'Join design' }).element();
    for (const inPane of [false, true]) {
      container.classList.toggle('pane-content', inPane);
      for (const dir of ['ltr', 'rtl']) {
        container.dir = dir;
        const end = dir === 'rtl' ? 'left' : 'right';
        expect(link.getBoundingClientRect()[end]).toBeCloseTo(join.getBoundingClientRect()[end]);
      }
    }
  });

  it('keeps the Overview link in the empty panel after joining every room', async () => {
    const { getByRole } = await preview([room('general', { viewerIsMember: true })]);
    await expect
      .element(getByRole('link', { name: 'Show all rooms' }))
      .toHaveAttribute('href', '/chat/-/rooms');
    await expect.element(page.getByText("You've joined every room you can join.")).toBeVisible();
    await expect.element(getByRole('textbox')).not.toBeInTheDocument();
  });

  it.each([true, false])(
    'restores focus after leaving a held row (can rejoin: %s)',
    async (canRejoin) => {
      const design = $state(room('design'));
      const { getByRole, directory } = await preview([design]);
      await getByRole('button', { name: 'Join design' }).click();
      await expect.element(getByRole('link', { name: 'design' })).toHaveFocus();
      // The projected member cannot join again until the leave is confirmed.
      design.viewerIsMember = true;
      design.viewerCanJoinRoom = false;
      design.viewerCanRejoin = canRejoin;
      directory.acknowledgeMembership('design', true);
      await userEvent.keyboard('{Tab}');
      await expect.element(getByRole('button', { name: 'Joined: leave design' })).toHaveFocus();
      await userEvent.keyboard('{Enter}');
      await expect.element(getByRole('button', { name: 'Leave room' })).toHaveFocus();
      await userEvent.keyboard('{Enter}');
      await expect.element(getByRole('dialog')).not.toBeInTheDocument();
      await expect
        .element(
          canRejoin
            ? getByRole('button', { name: 'Join design' })
            : getByRole('link', { name: 'Show all rooms' })
        )
        .toHaveFocus();
    }
  );

  it('keeps all five rows through successive joins but still updates live', async () => {
    const now = Date.now();
    const rooms = $state([
      room('gdpr', { viewerInvitation: invite }),
      ...['team-12', 'team-11', 'team-10'].map((name, i) =>
        room(name, { createdAt: new Date(now - i * 1000).toISOString(), memberCount: 0 })
      ),
      room('memes', { memberCount: 170 }),
      room('coffee', { memberCount: 155 }),
      room('chess', { memberCount: 4 })
    ]);
    const { getByRole, container, directory } = await preview(rooms);
    const names = () => [...container.querySelectorAll('li a')].map((link) => link.textContent);
    const order = ['gdpr', 'team-12', 'team-11', 'memes', 'coffee'];
    expect(names()).toEqual(order);
    for (const id of ['team-12', 'team-11']) {
      await getByRole('button', { name: 'Join ' + id }).click();
      await expect.element(getByRole('button', { name: 'Joined: leave ' + id })).toBeVisible();
      expect(names()).toEqual(order);
      const joined = rooms.find((r) => r.id === id)!;
      joined.viewerIsMember = true;
      joined.viewerCanJoinRoom = false;
      directory.acknowledgeMembership(id, true);
    }
    await expect.element(getByRole('heading', { name: 'Rooms to join (5)' })).toBeVisible();
    expect(names()).toEqual(order);

    rooms.push(room('announcements', { viewerInvitation: { ...invite, id: 'second' } }));
    await expect.poll(names).toEqual(['announcements', 'team-12', 'team-11', 'gdpr', 'memes']);
    // Archived rooms leave the navigation projection.
    rooms.splice(
      rooms.findIndex((r) => r.id === 'memes'),
      1
    );
    await expect.poll(names).toEqual(['announcements', 'team-12', 'team-11', 'gdpr', 'coffee']);
  });

  it('ranks five actionable rooms and holds a joined row in place for one Overview visit', async () => {
    const initialRooms = [
      room('old', { memberCount: 10 }),
      room('large', { memberCount: 40 }),
      room('hidden', { viewerCanJoinRoom: false }),
      room('joined', { viewerIsMember: true }),
      room('universal', { isUniversal: true }),
      room('invite', { viewerInvitation: invite, viewerCanJoinRoom: false }),
      room('also-invited', { viewerInvitation: invite }),
      room('recent', { createdAt: new Date(Date.now() - 10000).toISOString() }),
      room('latest', { createdAt: new Date().toISOString() })
    ];
    const { getByRole, container, directory, unmount } = await preview(initialRooms);
    const names = (root: Element) =>
      [...root.querySelectorAll('li')].map((e) => e.querySelector('a')?.textContent);
    const order = ['also-invited', 'invite', 'latest', 'recent', 'large'];
    expect(names(container)).toEqual(order);
    await expect.element(getByRole('heading', { name: 'Rooms to join (6)' })).toBeVisible();
    const latest = getByRole('link', { name: 'latest' });
    await expect.element(latest).toHaveAttribute('href', '/chat/-/latest');
    await getByRole('button', { name: 'Join latest' }).click();
    await expect.element(getByRole('heading', { name: 'Rooms to join (5)' })).toBeVisible();
    await expect.element(latest).toHaveFocus();
    expect(names(container)).toEqual(order);
    // Acknowledgement clears the optimistic overlay before the next visit.
    initialRooms.find((room) => room.id === 'latest')!.viewerIsMember = true;
    directory.acknowledgeMembership('latest', true);
    expect(directory.justJoinedIds.has('latest')).toBe(false);
    await expect.element(getByRole('link', { name: 'latest' })).toBeVisible();
    expect(names(container)).toEqual(order);
    await unmount();
    const next = await render(ServerOverviewRooms, { directory, serverSegment: '-' });
    expect(names(next.container)).toEqual(['also-invited', 'invite', 'recent', 'large', 'old']);
  });
});
