import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
import { RoomKind } from '@chatto/api-types/api/v1/rooms_pb';
import '../app.css';
import { afterEach, describe, it, expect, vi } from 'vitest';
import { page, userEvent } from 'vitest/browser';
import { flushSync, settled } from 'svelte';
import { render } from 'vitest-browser-svelte';
import { goto } from '$app/navigation';
import { createTestServerScope } from '$lib/test-utils/serverScope.svelte';
import { previewDirectory, previewRoom } from '$lib/test-utils/roomDirectory';
import RoomDirectory from './RoomDirectory.svelte';
import Harness from './RoomDirectoryTestHarness.svelte';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { RoomDirectoryStore, type DirectoryRoom } from '$lib/state/servers/roomDirectory';
import type { RoomsListItem } from '$lib/state/servers/navigation';

vi.mock('$app/navigation', () => ({
  pushState: vi.fn(),
  goto: vi.fn()
}));
vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

const room = (id: string, overrides: Partial<DirectoryRoom> = {}): DirectoryRoom => ({
  id,
  name: overrides.name ?? id,
  description: overrides.description ?? null,
  archived: overrides.archived ?? false,
  isConversation: overrides.isConversation,
  isPrivate: overrides.isPrivate,
  isUniversal: overrides.isUniversal ?? false,
  viewerCanJoinRoom: overrides.viewerCanJoinRoom ?? true,
  viewerInvitation: overrides.viewerInvitation,
  format: overrides.format,
  memberCount: overrides.memberCount,
  createdAt: overrides.createdAt
});

const listedRoom = (id: string, overrides: Partial<RoomsListItem> = {}): RoomsListItem => ({
  id,
  name: overrides.name ?? id,
  type: overrides.type ?? RoomKind.CHANNEL,
  isUniversal: overrides.isUniversal ?? false,
  viewerIsMember: overrides.viewerIsMember ?? true,
  viewerCanJoinRoom: overrides.viewerCanJoinRoom ?? true,
  viewerCanManageRoom: overrides.viewerCanManageRoom ?? false,
  viewerNotificationCount: overrides.viewerNotificationCount ?? 0,
  viewerImportantNotificationCount: overrides.viewerImportantNotificationCount ?? 0,
  members: overrides.members ?? []
});

const joined = (id: string): RoomsListItem => listedRoom(id, { viewerIsMember: true });

function findButton(container: Element, label: string): HTMLButtonElement | undefined {
  return [...container.querySelectorAll('button')].find((b) => b.textContent?.trim() === label) as
    HTMLButtonElement | undefined;
}

function directoryGroup(name: string, viewerCanCreateRoom: boolean) {
  return {
    id: name,
    name,
    roomIds: [],
    viewerCanManageGroup: !viewerCanCreateRoom,
    viewerCanCreateRoom
  };
}

describe('RoomDirectory', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('restores a ready visit before yielding to a timer or animation frame', async () => {
    const host = document.createElement('div');
    host.style.cssText = 'height: 120px; overflow: auto';
    document.body.append(host);
    const rooms = Array.from({ length: 10 }, (_, i) => previewRoom(`project-${i}`));
    const view = await render(RoomDirectory, {
      target: host,
      props: {
        directory: previewDirectory(rooms),
        serverSegment: '-',
        scrollContainer: host,
        visit: { text: 'project', filter: 'all', heldIds: [], top: 200 }
      }
    });
    try {
      // Wait for Svelte's DOM work without advancing to the next frame.
      await settled();
      expect(host.scrollTop).toBe(200);
    } finally {
      await view.unmount();
      host.remove();
    }
  });

  it('hides the toolbar action without creation access, even for group managers', async () => {
    const { getByRole } = await render(Harness, {
      initialRooms: [room('general')],
      roomGroups: [{ ...directoryGroup('Lobby', false), roomIds: ['general'] }]
    });
    await expect
      .element(getByRole('button', { name: 'New room', exact: true }))
      .not.toBeInTheDocument();
  });

  it('opens the only eligible group directly and restores focus on cancellation', async () => {
    createTestServerScope();
    const { getByRole } = await render(Harness, {
      initialRooms: [],
      roomGroups: [directoryGroup('Lobby', false), directoryGroup('Projects', true)]
    });
    const trigger = getByRole('button', { name: 'New room', exact: true });
    await expect.element(trigger).not.toHaveAttribute('aria-haspopup');
    await expect.element(trigger).not.toHaveAttribute('aria-expanded');
    await getByRole('textbox').fill('  orchard  ');
    await userEvent.keyboard('{Tab}{Tab}{Tab}');
    await expect.element(trigger).toHaveFocus();
    await userEvent.keyboard('{Enter}');
    const dialog = getByRole('dialog', { name: 'New room in Projects' });
    await expect.element(dialog.getByRole('textbox')).toHaveValue('orchard');
    await dialog.getByRole('button', { name: 'Cancel' }).click();
    await expect.element(trigger).toHaveFocus();
    await expect.element(getByRole('textbox')).toHaveValue('  orchard  ');
  });

  it('lists only eligible groups in directory order and restores toolbar focus', async () => {
    createTestServerScope();
    const { getByRole, rerender } = await render(Harness, {
      initialRooms: [],
      roomGroups: [
        directoryGroup('Zoo', true),
        directoryGroup('Lobby', false),
        directoryGroup('Art', true)
      ]
    });
    const trigger = getByRole('button', { name: 'New room', exact: true });
    await expect.element(trigger).toHaveAttribute('aria-haspopup', 'menu');
    await expect.element(trigger).toHaveAttribute('aria-expanded', 'false');
    await getByRole('textbox').fill('  sketch  ');
    await trigger.click();
    await expect.element(trigger).toHaveAttribute('aria-expanded', 'true');
    const menu = getByRole('menu', { name: 'New room' });
    await expect.element(menu.getByRole('menuitem', { name: 'Zoo' })).toHaveFocus();
    expect(
      menu
        .getByRole('menuitem')
        .elements()
        .map((item) => item.textContent?.trim())
    ).toEqual(['Zoo', 'Art']);
    await userEvent.keyboard('{Escape}');
    await expect.element(trigger).toHaveFocus();
    await expect.element(trigger).toHaveAttribute('aria-expanded', 'false');
    await userEvent.keyboard('{Enter}');
    await expect.element(menu.getByRole('menuitem', { name: 'Zoo' })).toHaveFocus();
    await userEvent.keyboard('{ArrowDown}{Enter}');
    const dialog = getByRole('dialog', { name: 'New room in Art' });
    await expect.element(dialog.getByRole('textbox')).toHaveValue('sketch');
    await userEvent.keyboard('{Escape}');
    await expect.element(trigger).toHaveFocus();
    await trigger.click();
    await expect.element(menu).toBeVisible();
    await rerender({ roomGroups: [directoryGroup('Art', true)] });
    await expect.element(menu).not.toBeInTheDocument();
    await expect.element(trigger).toHaveFocus();
    await expect.element(trigger).not.toHaveAttribute('aria-haspopup');
    await rerender({ roomGroups: [directoryGroup('Zoo', true), directoryGroup('Art', true)] });
    await expect.element(trigger).toHaveAttribute('aria-expanded', 'false');
  });

  it('focuses search when creation access is lost while the group menu is open', async () => {
    const { getByRole, rerender } = await render(Harness, {
      initialRooms: [],
      roomGroups: [directoryGroup('Zoo', true), directoryGroup('Art', true)]
    });
    const trigger = getByRole('button', { name: 'New room', exact: true });
    await trigger.click();
    const menu = getByRole('menu', { name: 'New room' });
    await expect.element(menu.getByRole('menuitem', { name: 'Zoo' })).toHaveFocus();

    await rerender({ roomGroups: [directoryGroup('Zoo', false), directoryGroup('Art', false)] });
    await expect.element(menu).not.toBeInTheDocument();
    await expect.element(trigger).not.toBeInTheDocument();
    await expect.element(getByRole('textbox')).toHaveFocus();
  });

  it.each([
    ['a'.repeat(31), 'New room'],
    ['bad\u0007name', 'New room']
  ])('does not propose the invalid search %s as a name', async (query, action) => {
    createTestServerScope();
    const { getByRole } = await render(Harness, {
      initialRooms: [],
      roomGroups: [directoryGroup('Art', true)]
    });
    await getByRole('textbox').fill(query);
    await expect.element(getByRole('button', { name: /New room “/ })).not.toBeInTheDocument();
    await getByRole('button', { name: action, exact: true }).click();
    const name = getByRole('dialog').getByRole('textbox');
    await expect.element(name).toHaveValue('');
    await expect.element(name).not.toHaveAttribute('aria-invalid', 'true');
  });

  it('uses each group settings link’s localised name as its hover hint', async () => {
    const { getByRole } = await render(Harness, {
      initialRooms: [],
      roomGroups: ['Studio', 'Lobby'].map((name) => ({
        ...directoryGroup(name, false),
        viewerCanManageGroup: true
      }))
    });
    try {
      for (const [locale, label] of [
        ['de-DE', 'Gruppeneinstellungen'],
        ['ar', 'إعدادات المجموعة']
      ] as const) {
        await loadLocaleMessages(locale);
        for (const group of ['Studio', 'Lobby']) {
          const name = `${label}: ${group}`;
          await expect
            .element(getByRole('link', { name, exact: true }))
            .toHaveAttribute('title', name);
        }
      }
    } finally {
      await loadLocaleMessages('en-GB');
    }
  });

  it('shows empty creatable groups except under Joined and proposes the search as the name', async () => {
    const createRoom = vi.fn().mockResolvedValue({ id: 'new-room' });
    createTestServerScope({
      api: { createRoom, joinRoom: vi.fn() },
      store: { ensureRoomAvailable: vi.fn() }
    });
    const { getByRole } = await render(Harness, {
      initialRooms: [room('other')],
      roomGroups: [
        {
          id: 'a',
          name: 'Art',
          roomIds: [],
          viewerCanManageGroup: false,
          viewerCanCreateRoom: true
        },
        {
          id: 'b',
          name: 'Lobby',
          roomIds: [],
          viewerCanManageGroup: true,
          viewerCanCreateRoom: false
        }
      ]
    });
    const settings = getByRole('link', { name: 'Group settings: Lobby', exact: true });
    await expect.element(settings).toHaveAttribute('title', 'Group settings: Lobby');
    await expect.element(settings).toHaveAttribute('href', '/chat/-/manage/room-groups/b');
    await expect.element(page.getByText('No rooms in this group yet.').first()).toBeVisible();
    await getByRole('textbox').fill('  board  ');
    await getByRole('radio', { name: 'Joined', exact: true }).click();
    await expect.element(getByRole('heading', { name: /Art/ })).not.toBeInTheDocument();
    await expect.element(settings).not.toBeInTheDocument();
    await expect.element(getByRole('button', { name: 'New room', exact: true })).toBeVisible();
    await expect.element(page.getByText('No rooms match “board”.')).toBeVisible();
    for (const name of ['Not joined', 'All']) {
      await getByRole('radio', { name, exact: true }).click();
      await expect.element(getByRole('button', { name: 'New room “board”' })).toBeVisible();
    }
    await getByRole('button', { name: 'New room “board”' }).click();
    const dialog = getByRole('dialog', { name: 'New room in Art' });
    await expect.element(dialog.getByRole('textbox')).toHaveValue('board');
    await dialog.getByRole('button', { name: 'Create room' }).click();
    const open = getByRole('button', { name: 'Open room', exact: true });
    await expect.element(open).toBeVisible();
    await expect.element(page.getByPlaceholder('Search rooms...')).toHaveValue('');
    await open.click();
    expect(createRoom).toHaveBeenCalledWith(
      expect.objectContaining({ groupId: 'a', name: 'board' })
    );
    expect(goto).toHaveBeenCalledWith('/chat/-/new-room');
    await expect.element(getByRole('textbox')).toHaveValue('');
    await expect.element(getByRole('dialog')).not.toBeInTheDocument();
  });

  it('renders a row per non-archived room with a Join button when not joined', async () => {
    const { container } = await render(Harness, {
      props: {
        initialRooms: [room('r1'), room('r2', { archived: true }), room('r3')],
        joinedRooms: [],
        roomGroups: null
      }
    });
    flushSync();

    const items = container.querySelectorAll('li');
    // r2 is archived → filtered out of `visibleRooms`. r1 and r3 render.
    expect(items.length).toBe(2);

    const joinButtons = [...container.querySelectorAll('button')].filter(
      (b) => b.textContent?.trim() === 'Join'
    );
    expect(joinButtons.length).toBe(2);
  });

  it('renders "Joined" for rooms in the joined membership set', async () => {
    const { container } = await render(Harness, {
      props: {
        initialRooms: [room('r1'), room('r2')],
        joinedRooms: [joined('r1')],
        roomGroups: null
      }
    });
    flushSync();

    // Each row has at most one button (the join/joined/leave control).
    // For the joined row, both "Joined" and "Leave" labels live in the
    // button as sibling spans (hover swaps them via group-hover classes),
    // so we look for either via textContent.
    expect(container.textContent).toContain('Joined');
    expect(container.textContent).toContain('Join');
  });

  it('renders universal joined rooms without a leave action', async () => {
    const { container } = await render(Harness, {
      props: {
        initialRooms: [room('general', { isUniversal: true })],
        joinedRooms: [joined('general')],
        roomGroups: null
      }
    });
    flushSync();

    // Only the globe icon marks the room; no text label takes the name's width.
    expect(container.textContent).not.toContain('Universal');
    expect(container.querySelector('[role="img"][aria-label="Universal"]')).not.toBeNull();
    // Scope to the room list: the membership filter also has a "Joined" option.
    expect(container.querySelector('ul')?.textContent).toContain('Joined');
    expect(container.querySelector('ul')?.textContent).toContain('Everyone');
    expect(container.querySelector('ul button')).toBeNull();
    expect(container.textContent).not.toContain('Leave');
    expect(findButton(container, 'Universal')).toBeUndefined();
  });

  it('does not treat listable non-member rooms as joined', async () => {
    const { container } = await render(Harness, {
      props: {
        initialRooms: [room('moar-stuff')],
        joinedRooms: [listedRoom('moar-stuff', { viewerIsMember: false })],
        roomGroups: null
      }
    });
    flushSync();

    expect(container.querySelector('ul')?.textContent).not.toContain('Joined');
    expect(findButton(container, 'Join')).toBeDefined();
  });

  it('links every room by name and keeps its membership action separate', async () => {
    const { getByRole } = await render(Harness, {
      initialRooms: [room('design'), room('voice-lounge', { format: RoomFormat.CALL })],
      joinedRooms: [joined('design')]
    });

    for (const name of ['design', 'voice-lounge']) {
      const link = getByRole('link', { name, exact: true });
      await expect.element(link).toHaveAttribute('href', `/chat/-/${name}`);
      await expect.element(link.element().closest('li')).toHaveClass('selectable-list-item');
      expect(link.element().querySelector('button')).toBeNull();
    }
    (getByRole('link', { name: 'voice-lounge' }).element() as HTMLElement).focus();
    await userEvent.keyboard('{Tab}');
    await expect.element(getByRole('button', { name: 'Join voice-lounge' })).toHaveFocus();
  });

  it('opens invited restricted rooms and returns to restricted when the invitation is cleared', async () => {
    const invitedRoom = room('private', {
      viewerCanJoinRoom: false,
      viewerInvitation: {
        id: 'invite-1',
        senderId: 'alice',
        expiresAt: new Date('2099-01-01'),
        viewerCanAccept: true
      }
    });
    const { container, rerender } = await render(Harness, { initialRooms: [invitedRoom] });
    await expect.element(page.getByText('Invited', { exact: true })).toBeVisible();
    const link = container.querySelector('a');
    expect(link?.getAttribute('href')).toBe('/chat/-/private');
    expect(findButton(container, 'Join')).toBeUndefined();
    // Canonical expiry or handling removes the invitation from the room view.
    await rerender({ initialRooms: [room('private', { viewerCanJoinRoom: false })] });
    await expect.element(page.getByText('Restricted', { exact: true })).toBeVisible();
    expect(container.querySelector('a')).toBe(link);
    expect(container.textContent).not.toContain('Invited');
  });

  it('renders "Restricted" for rooms the viewer cannot join', async () => {
    const { container } = await render(Harness, {
      props: {
        initialRooms: [room('locked', { viewerCanJoinRoom: false })],
        joinedRooms: [],
        roomGroups: null
      }
    });
    flushSync();

    expect(container.textContent).toContain('Restricted');
  });

  it('explains the Restricted label in touch-readable help', async () => {
    await render(Harness, {
      props: {
        initialRooms: [room('locked', { viewerCanJoinRoom: false })],
        joinedRooms: [],
        roomGroups: null
      }
    });

    await page.getByRole('button', { name: 'More information' }).click();
    await expect
      .element(page.getByText("You don't have permission to join this room"))
      .toBeVisible();
  });

  it('reveals the Leave action on keyboard focus, not only on hover', async () => {
    const { container } = await render(Harness, {
      props: { initialRooms: [room('r1')], joinedRooms: [joined('r1')], roomGroups: null }
    });
    flushSync();
    const button = [...container.querySelectorAll('button')].find((candidate) =>
      candidate.textContent?.includes('Joined')
    ) as HTMLButtonElement;
    const visibleLabel = () =>
      [...button.querySelectorAll('span:not([aria-hidden]):not(:has(span))')]
        .filter((label) => getComputedStyle(label).visibility === 'visible')
        .map((label) => label.textContent?.trim());

    expect(visibleLabel()).toEqual(['Joined']);
    button.focus();
    await expect.poll(visibleLabel).toEqual(['Leave']);
  });

  it.each(['All', 'Joined'])('restores focus after confirming Leave under %s', async (filter) => {
    const { getByRole } = await render(Harness, {
      initialRooms: [room('design')],
      joinedRooms: [joined('design')]
    });
    if (filter === 'Joined') await getByRole('radio', { name: filter, exact: true }).click();
    (getByRole('link', { name: 'design' }).element() as HTMLElement).focus();
    await userEvent.keyboard('{Tab}');
    await expect.element(getByRole('button', { name: 'Joined: leave design' })).toHaveFocus();
    await userEvent.keyboard('{Enter}');
    await expect.element(getByRole('button', { name: 'Leave room' })).toHaveFocus();
    await userEvent.keyboard('{Enter}');
    await expect.element(getByRole('dialog')).not.toBeInTheDocument();
    await expect.element(getByRole('button', { name: 'Join design' })).toHaveFocus();
  });

  it('reserves the rendered row height before Back reveals offscreen rooms', async () => {
    const rooms = [
      room('team-a'),
      room('team-b', { memberCount: 2 }),
      room('team-restricted', { viewerCanJoinRoom: false }),
      room('team-invited', {
        viewerInvitation: {
          id: 'invite-1',
          senderId: 'alice',
          expiresAt: new Date('2099-01-01'),
          viewerCanAccept: true
        }
      })
    ];
    const { container, getByRole } = await render(Harness, {
      initialRooms: rooms,
      roomGroups: [{ ...directoryGroup('Teams', false), roomIds: rooms.map((r) => r.id) }]
    });
    for (const query of ['', 'team']) {
      if (query) await getByRole('textbox').fill(query);
      const rows = container.querySelectorAll<HTMLElement>('[data-directory-room]');
      expect(rows).toHaveLength(rooms.length);
      for (const width of [390, 900]) {
        container.style.width = width + 'px';
        for (const row of rows) {
          // A fresh row has no remembered size for content-visibility: auto.
          const placeholder = row.cloneNode(false) as HTMLElement;
          placeholder.style.contentVisibility = 'hidden';
          row.after(placeholder);
          row.style.contentVisibility = 'visible';
          expect.soft(placeholder.offsetHeight, row.dataset.directoryRoom).toBe(row.offsetHeight);
          placeholder.remove();
        }
      }
    }
  });

  it('widens the status column for long translations instead of overflowing', async () => {
    await loadLocaleMessages('ru-RU');
    try {
      const { container } = await render(Harness, {
        props: {
          initialRooms: [room('r1'), room('r2')],
          joinedRooms: [joined('r1')],
          roomGroups: null
        }
      });
      flushSync();
      const contents = [...container.querySelectorAll<HTMLElement>('li .button-content')];
      // Joined (Присоединился) and Join (Присоединяйтесь) are wider than w-28.
      expect(contents).toHaveLength(2);
      for (const content of contents) {
        expect(content.scrollWidth).toBeLessThanOrEqual(content.clientWidth);
      }
    } finally {
      await loadLocaleMessages('en-GB');
    }
  });

  it('shows the empty state when there are no visible rooms', async () => {
    const { container } = await render(Harness, {
      props: {
        initialRooms: [],
        joinedRooms: [],
        roomGroups: null
      }
    });
    flushSync();

    expect(container.textContent).toContain('No rooms in this server yet');
  });

  it('groups rooms by section when a layout is provided', async () => {
    const { container } = await render(Harness, {
      props: {
        initialRooms: [room('r1', { name: 'general' }), room('r2', { name: 'random' })],
        joinedRooms: [],
        roomGroups: [{ id: 'sec', name: 'Important', viewerCanManageGroup: false, roomIds: ['r1'] }]
      }
    });
    flushSync();

    // The section header is rendered.
    expect(container.textContent).toContain('Important');

    expect(container.querySelector('h2')?.textContent).toContain('(1)');
    const list = container.querySelector('ul[aria-label="Important"]')!;
    expect(list.querySelectorAll('li')).toHaveLength(1);
    expect(list.querySelector('a')?.textContent).toBe('general');
  });

  // -- "Join all" group action -----------------------------------------------

  it('renders "Join all" on a group card with two joinable, non-joined room', async () => {
    const { container } = await render(Harness, {
      props: {
        initialRooms: [room('a'), room('b')],
        joinedRooms: [],
        roomGroups: [
          { id: 'g1', name: 'Group One', viewerCanManageGroup: false, roomIds: ['a', 'b'] }
        ]
      }
    });
    flushSync();
    expect(findButton(container, 'Join all 2')).toBeDefined();
  });

  it('hides "Join all" when every room in the group is already joined', async () => {
    await render(Harness, {
      props: {
        initialRooms: [room('a'), room('b')],
        joinedRooms: [joined('a'), joined('b')],
        roomGroups: [
          { id: 'g1', name: 'All Joined', viewerCanManageGroup: false, roomIds: ['a', 'b'] }
        ]
      }
    });
    flushSync();
    expect(page.getByRole('button', { name: /^Join all/ }).elements()).toHaveLength(0);
  });

  it('hides "Join all" when no room in the group is joinable', async () => {
    await render(Harness, {
      props: {
        initialRooms: [
          room('a', { viewerCanJoinRoom: false }),
          room('b', { viewerCanJoinRoom: false })
        ],
        joinedRooms: [],
        roomGroups: [
          {
            id: 'g1',
            name: 'Restricted Only',
            viewerCanManageGroup: false,
            roomIds: ['a', 'b']
          }
        ]
      }
    });
    flushSync();
    expect(page.getByRole('button', { name: /^Join all/ }).elements()).toHaveLength(0);
  });

  it('clicking "Join all" calls directory.joinGroup with the group ID', async () => {
    // Spy on the store prototype so the harness's own instance picks it up.
    const spy = vi
      .spyOn(RoomDirectoryStore.prototype, 'joinGroup')
      .mockResolvedValue({ ok: true, joinedRoomIds: ['a'] });

    const { container } = await render(Harness, {
      props: {
        initialRooms: [room('a'), room('b')],
        joinedRooms: [],
        roomGroups: [{ id: 'g1', name: 'Mixed', viewerCanManageGroup: false, roomIds: ['a', 'b'] }]
      }
    });
    flushSync();

    const btn = findButton(container, 'Join all 2');
    expect(btn).toBeDefined();
    btn!.click();

    expect(spy).toHaveBeenCalledWith('g1');
  });

  // Filter is bound via bind:value; this confirms the search-match derivation
  // wires through to the rendered list.
  it('filters by search query (case-insensitive, matches name or description)', async () => {
    const { container } = await render(Harness, {
      props: {
        initialRooms: [
          room('r1', { name: 'general' }),
          room('r2', { name: 'random', description: 'off-topic chat' })
        ],
        joinedRooms: [],
        roomGroups: null
      }
    });
    flushSync();

    const input = container.querySelector('input[type="text"]') as HTMLInputElement;
    input.value = 'off-topic';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    flushSync();

    const items = container.querySelectorAll('li');
    expect(items.length).toBe(1);
    expect(items[0].textContent).toContain('random');
  });

  it('filters by membership and explains an empty filter', async () => {
    const { container } = await render(Harness, {
      props: {
        initialRooms: [room('general'), room('random')],
        joinedRooms: [joined('general')],
        roomGroups: null
      }
    });
    flushSync();
    const rowNames = () => [...container.querySelectorAll('li')].map((li) => li.textContent ?? '');

    await page.getByRole('radio', { name: 'Not joined' }).click();
    expect(rowNames()).toEqual([expect.stringContaining('random')]);

    await page.getByRole('radio', { name: 'Joined', exact: true }).click();
    expect(rowNames()).toEqual([expect.stringContaining('general')]);

    await page.getByRole('radio', { name: 'All', exact: true }).click();
    expect(rowNames()).toHaveLength(2);
  });

  it('shows a membership empty state instead of the no-results message', async () => {
    await render(Harness, {
      props: { initialRooms: [room('general')], joinedRooms: [], roomGroups: null }
    });

    await page.getByRole('radio', { name: 'Joined', exact: true }).click();
    await expect.element(page.getByText("You haven't joined any rooms yet.")).toBeVisible();
  });

  it('labels only new rooms that the viewer has not joined', async () => {
    const now = new Date().toISOString();
    const { container } = await render(Harness, {
      props: {
        initialRooms: [
          room('fresh', { createdAt: now }),
          room('joined-fresh', { createdAt: now }),
          room('old', { createdAt: '2020-01-01T00:00:00Z' })
        ],
        joinedRooms: [joined('joined-fresh')],
        roomGroups: null
      }
    });
    flushSync();

    const hasNewDot = (id: string) =>
      !![...container.querySelectorAll('li')]
        .find((li) => li.textContent?.includes(id))
        ?.querySelector('[role="img"][aria-label="New"]');
    expect(hasNewDot('fresh')).toBe(true);
    expect(hasNewDot('joined-fresh')).toBe(false);
    expect(hasNewDot('old')).toBe(false);
  });
});

describe('Directory panels', () => {
  it('shows loading instead of empty copy', async () => {
    const { getByRole } = await render(Harness, { initialRooms: [], loading: true });
    await expect.element(getByRole('status').last()).toBeVisible();
    await expect.element(page.getByText('No rooms in this server yet.')).not.toBeInTheDocument();
    await getByRole('textbox').fill('project');
    await expect.element(getByRole('status').last()).toBeVisible();
    await expect.element(page.getByText(/No rooms match/)).not.toBeInTheDocument();
  });

  it.each([true, false])(
    'recovers focus when a focused creation action disappears (toolbar=%s)',
    async (toolbar) => {
      const { getByRole, rerender } = await render(Harness, {
        initialRooms: [],
        roomGroups: [directoryGroup('Art', true)]
      });
      const action = getByRole('button', {
        name: toolbar ? 'New room' : 'New room in Art',
        exact: true
      });
      (action.element() as HTMLElement).focus();
      await expect.element(action).toHaveFocus();
      await rerender({ roomGroups: [directoryGroup('Art', false)] });
      await expect.element(getByRole('textbox')).toHaveFocus();
    }
  );

  it('leaves focus alone when a different creation action disappears', async () => {
    const { getByRole, rerender } = await render(Harness, {
      initialRooms: [],
      roomGroups: [directoryGroup('Art', true), directoryGroup('Zoo', true)]
    });
    const action = getByRole('button', { name: 'New room in Art' });
    (action.element() as HTMLElement).focus();
    await rerender({ roomGroups: [directoryGroup('Art', true), directoryGroup('Zoo', false)] });
    await expect.element(action).toHaveFocus();
  });

  it('orders rows by name, labels actions and exposes only supplied counts and joined calls', async () => {
    const { getByRole, container } = await render(Harness, {
      initialRooms: [
        room('zoo', { memberCount: 0, description: 'ideas' }),
        room('art', { format: RoomFormat.CALL, memberCount: 1 }),
        room('closed', { viewerCanJoinRoom: false })
      ],
      joinedRooms: [joined('art')],
      activeCallId: 'art',
      roomGroups: [{ ...directoryGroup('Fun', true), roomIds: ['zoo', 'art', 'closed'] }]
    });
    expect(
      [...container.querySelectorAll('li')].map((e) => e.querySelector('a')?.textContent)
    ).toEqual(['art', 'closed', 'zoo']);
    for (const name of ['New room in Fun', 'Joined: leave art', 'Join zoo'])
      await expect.element(getByRole('button', { name })).toBeVisible();
    expect(container.querySelector('[data-testid="active-call-pulse-icon"]')).not.toBeNull();
    expect(container.querySelector('[title="1 member"]')).not.toBeNull();
    expect(container.querySelector('[title="0 members"]')).not.toBeNull();
    expect(container.querySelectorAll('li')[1].textContent).not.toContain('·');
  });
});

describe('ranked discovery', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });
  it('shows only grouped matches in rank order, with accessible marks and a creation proposal', async () => {
    const { getByRole, container, rerender } = await render(Harness, {
      initialRooms: [
        room('a', { name: 'Café' }),
        room('b', { description: 'An excellent spot to sit and have a café.' }),
        room('c', { name: 'Cafe', isConversation: true })
      ],
      roomGroups: [{ ...directoryGroup('Kitchen', true), roomIds: ['a', 'b'] }]
    });
    const input = getByRole('textbox');
    await input.fill('cafe');
    await expect.element(getByRole('list', { name: 'Results' })).toBeVisible();
    expect(
      getByRole('link')
        .elements()
        .map((a) => a.textContent)
    ).toEqual(['Café', 'b']);
    await expect.element(getByRole('link', { name: 'Café', exact: true })).toBeVisible();
    expect([...container.querySelectorAll('mark')].map((m) => m.textContent)).toEqual([
      'Café',
      'café'
    ]);
    await input.fill('CAFÉ');
    await expect.element(getByRole('button', { name: /New room “/ })).toBeVisible();
    await input.fill('#another');
    await expect.element(getByRole('button', { name: 'New room “another”' })).toBeVisible();
    await getByRole('button', { name: 'Clear search' }).click();
    await expect.element(input).toHaveFocus();
    await input.fill('cafe');
    await userEvent.keyboard('{Escape}');
    await expect.element(input).toHaveValue('');
    await rerender({ roomGroups: [] });
    await input.fill('Cafe');
    expect(getByRole('link').elements()).toHaveLength(2);
  });
  it('offers All for a filtered miss and keeps joined and left rooms until the next edit', async () => {
    const { getByRole } = await render(Harness, { initialRooms: [room('design')] });
    const input = getByRole('textbox');
    await input.fill('des');
    await getByRole('radio', { name: 'Joined', exact: true }).click();
    await getByRole('button', { name: 'Search all rooms' }).click();
    await expect.element(input).toHaveFocus();
    await getByRole('radio', { name: 'Not joined' }).click();
    await getByRole('button', { name: 'Join design' }).click();
    await expect.element(getByRole('link', { name: 'design' })).toHaveFocus();
    await input.fill('desi');
    await expect.element(getByRole('link', { name: 'design' })).not.toBeInTheDocument();
    await getByRole('radio', { name: 'Joined', exact: true }).click();
    await getByRole('button', { name: 'Joined: leave design' }).click();
    await getByRole('dialog').getByRole('button', { name: 'Leave room' }).click();
    await expect.element(getByRole('button', { name: 'Join design' })).toHaveFocus();
    await input.fill('design');
    await expect.element(getByRole('link', { name: 'design' })).not.toBeInTheDocument();
  });
  it('updates the confirmation count live and dismisses it when no Join actions remain', async () => {
    const initialRooms = Array.from({ length: 6 }, (_, i) => room('team' + i));
    const { getByRole, rerender } = await render(Harness, {
      initialRooms,
      roomGroups: [{ ...directoryGroup('Teams', true), roomIds: initialRooms.map((r) => r.id) }]
    });
    await getByRole('button', { name: /^Join all/ }).click();
    await rerender({ initialRooms: initialRooms.slice(0, 3) });
    await expect.element(getByRole('dialog', { name: 'Join 3 rooms?' })).toBeVisible();
    await rerender({ initialRooms: [] });
    await expect.element(getByRole('dialog')).not.toBeInTheDocument();
    await rerender({ initialRooms });
    await expect.element(getByRole('dialog')).not.toBeInTheDocument();
  });
  it.each([0, 1, 5, 6])(
    'counts %i joinable rows, hides Join all during search and confirms above five',
    async (count) => {
      const spy = vi
        .spyOn(RoomDirectoryStore.prototype, 'joinGroup')
        .mockResolvedValue({ ok: true, joinedRoomIds: [] });
      const initialRooms = [
        ...Array.from({ length: count }, (_, i) => room('team' + i)),
        room('team-locked', { viewerCanJoinRoom: false }),
        room('team-invited', {
          viewerInvitation: { id: 'i', senderId: 's', expiresAt: new Date(), viewerCanAccept: true }
        })
      ];
      const { getByRole } = await render(Harness, {
        initialRooms,
        roomGroups: [{ ...directoryGroup('Teams', true), roomIds: initialRooms.map((r) => r.id) }]
      });
      const join = getByRole('button', { name: /^Join all/ });
      await getByRole('textbox').fill('team');
      await expect.element(join).not.toBeInTheDocument();
      await getByRole('textbox').fill('');
      await getByRole('radio', { name: 'Joined', exact: true }).click();
      await expect.element(join).not.toBeInTheDocument();
      await getByRole('radio', { name: 'Not joined' }).click();
      if (count < 2) {
        await expect.element(join).not.toBeInTheDocument();
        return;
      }
      await expect.element(join).toHaveAccessibleName(`Join all ${count} rooms in Teams`);
      await join.click();
      if (count > 5) {
        const dialog = getByRole('dialog', { name: 'Join 6 rooms?' });
        await dialog.getByRole('button', { name: 'Cancel' }).click();
        expect(spy).not.toHaveBeenCalled();
        await expect.element(join).toHaveFocus();
        await join.click();
        await dialog.getByRole('button', { name: 'Join 6 rooms' }).click();
      }
      expect(spy).toHaveBeenCalledExactlyOnceWith('Teams');
    }
  );
});

it('restores focus on a live removal without announcing the live count', async () => {
  const { getByRole, rerender } = await render(Harness, {
    initialRooms: [room('plan'), room('plan-b')]
  });
  const search = getByRole('textbox');
  await search.fill('plan');
  const announcement = getByRole('status');
  await expect.element(announcement).toMatchTextContent('2 rooms found');
  (getByRole('link', { name: 'plan', exact: true }).element() as HTMLElement).focus();
  await rerender({ initialRooms: [room('plan-b')] });
  await expect.element(search).toHaveFocus();
  await expect.element(announcement).toMatchTextContent('2 rooms found');
});

it('offers creation even when a visible name matches', async () => {
  const { getByRole } = await render(Harness, {
    initialRooms: [room('Straße'), room('Café'), room('Private', { isPrivate: true })],
    roomGroups: [{ ...directoryGroup('Art', true), roomIds: ['Straße', 'Café', 'Private'] }]
  });
  const input = getByRole('textbox');
  const proposal = getByRole('button', { name: /^New room “/ });
  await input.fill('strasse');
  await expect.element(proposal).toBeVisible();
  await input.fill('cafe');
  await expect.element(proposal).toBeVisible();
  await input.fill('private');
  await expect.element(proposal).toBeVisible();
});

it('does not recover focus from a result the viewer already left', async () => {
  const { getByRole, rerender } = await render(Harness, { initialRooms: [room('plan')] });
  await getByRole('textbox').fill('plan');
  const link = getByRole('link', { name: 'plan' }).element() as HTMLElement;
  link.focus();
  link.blur();
  await Promise.resolve();
  await rerender({ initialRooms: [] });
  await expect.element(getByRole('textbox')).not.toHaveFocus();
});

it('uses the description direction and reserves the second line for the group and count at 320px', async () => {
  const { container, getByRole, rerender } = await render(Harness, {
    initialRooms: [room('project', { memberCount: 2, description: 'العربية' })],
    roomGroups: [{ ...directoryGroup('Projects', true), roomIds: ['project'] }]
  });
  const input = getByRole('textbox');
  await input.fill('project');
  const list = getByRole('list').element() as HTMLElement;
  list.style.width = '390px';
  const description = container.querySelector('[title="العربية"]') as HTMLElement;
  expect(getComputedStyle(description).direction).toBe('rtl');
  const separator = description.parentElement!.parentElement!.previousElementSibling!;
  expect(
    description.getBoundingClientRect().left - separator.getBoundingClientRect().right
  ).toBeCloseTo(6, 0);
  expect(description.clientWidth).toBeLessThan(80);
  expect(description.clientWidth).toBeGreaterThan(0);
  await rerender({
    initialRooms: [room('project', { memberCount: 2, description: 'العربية '.repeat(30) })]
  });
  const count = container.querySelector('[title="2 members"]')!;
  expect(count.clientWidth).toBe(count.scrollWidth);
  list.style.width = '320px';
  expect(description.clientWidth).toBe(0);
  expect(getComputedStyle(count).flexShrink).toBe('0');
  await input.fill('العرب');
  expect(description.clientWidth).toBeGreaterThan(0);
});

it('spaces the two filtered empty state actions equally', async () => {
  const { container, getByRole } = await render(Harness, {
    initialRooms: [room('project')],
    joinedRooms: [joined('project')],
    roomGroups: [{ ...directoryGroup('Projects', true), roomIds: ['project'] }]
  });
  await getByRole('radio', { name: 'Not joined' }).click();
  await getByRole('textbox').fill('proj');
  const all = getByRole('button', { name: 'Search all rooms' }).element().getBoundingClientRect();
  const proposal = getByRole('button', { name: 'New room “proj”' })
    .element()
    .getBoundingClientRect();
  const title = page.getByText('No rooms to join match “proj”.').element().getBoundingClientRect();
  expect(proposal.top - all.bottom).toBeCloseTo(all.top - title.bottom, 0);

  container.style.width = '288px';
  await getByRole('textbox').fill('W'.repeat(30));
  const button = getByRole('button', { name: /^New room “/ }).element();
  expect(button.clientWidth).toBeLessThanOrEqual(container.clientWidth);
});

it.each([
  ['rtl', 'ltr', 'project-alpha-migration', 'proje'],
  ['ltr', 'rtl', 'العربية للمشاريع التجريبية', 'العرب']
])(
  'truncates the name in its own direction on a %s page',
  async (pageDir, nameDir, name, query) => {
    const { container, getByRole } = await render(Harness, {
      initialRooms: [room('r', { name })],
      roomGroups: [{ ...directoryGroup('Projects', false), roomIds: ['r'] }]
    });
    container.dir = pageDir;
    container.style.width = '288px';
    const link = getByRole('link', { name, exact: true });
    for (const text of ['', query]) {
      if (text) await getByRole('textbox').fill(text);
      const anchor = link.element();
      expect(getComputedStyle(anchor).direction).toBe(nameDir);
      expect(anchor.scrollWidth).toBeGreaterThan(anchor.clientWidth);
      if (text) {
        const mark = anchor.querySelector('mark')!;
        expect(mark.textContent).toBe(query);
        expect(getComputedStyle(mark).textDecorationLine).toBe('underline');
        expect(mark.getBoundingClientRect().left).toBeGreaterThanOrEqual(
          anchor.getBoundingClientRect().left - 1
        );
        expect(mark.getBoundingClientRect().right).toBeLessThanOrEqual(
          anchor.getBoundingClientRect().right + 1
        );
      }
    }
  }
);
