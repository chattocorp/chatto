import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
import { RoomKind } from '@chatto/api-types/api/v1/rooms_pb';
import '../app.css';
import { afterEach, describe, it, expect, vi } from 'vitest';
import { page, userEvent } from 'vitest/browser';
import { flushSync } from 'svelte';
import { render } from 'vitest-browser-svelte';
import { goto } from '$app/navigation';
import { createTestServerScope } from '$lib/test-utils/serverScope.svelte';
import Harness from './RoomDirectoryTestHarness.svelte';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { RoomDirectoryStore, type DirectoryRoom } from '$lib/state/server/roomDirectory';
import type { RoomsListItem } from '$lib/state/server/navigation';

vi.mock('$app/navigation', async (original) => ({
  ...(await original<typeof import('$app/navigation')>()),
  goto: vi.fn()
}));
vi.mock(
  '$lib/state/server/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

const room = (id: string, overrides: Partial<DirectoryRoom> = {}): DirectoryRoom => ({
  id,
  name: overrides.name ?? id,
  description: overrides.description ?? null,
  archived: overrides.archived ?? false,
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

  it('hides the toolbar action without creation access, even for group managers', async () => {
    const { getByRole } = render(Harness, {
      initialRooms: [room('general')],
      roomGroups: [{ ...directoryGroup('Lobby', false), roomIds: ['general'] }]
    });
    await expect
      .element(getByRole('button', { name: 'New room', exact: true }))
      .not.toBeInTheDocument();
  });

  it('opens the only eligible group directly and restores focus on cancellation', async () => {
    createTestServerScope();
    const { getByRole } = render(Harness, {
      initialRooms: [],
      roomGroups: [directoryGroup('Lobby', false), directoryGroup('Projects', true)]
    });
    const trigger = getByRole('button', { name: 'New room', exact: true });
    await expect.element(trigger).not.toHaveAttribute('aria-haspopup');
    await expect.element(trigger).not.toHaveAttribute('aria-expanded');
    await getByRole('textbox').fill('  orchard  ');
    await userEvent.keyboard('{Tab}{Tab}');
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
    const { getByRole, rerender } = render(Harness, {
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
    const { getByRole, rerender } = render(Harness, {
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

  it('shows empty creatable groups except under Joined and proposes the search as the name', async () => {
    const createRoom = vi.fn().mockResolvedValue({ id: 'new-room' });
    createTestServerScope({
      api: { createRoom, joinRoom: vi.fn() },
      store: { ensureRoomAvailable: vi.fn() }
    });
    const { getByRole } = render(Harness, {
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
    await expect.element(getByRole('heading', { name: /Lobby/ })).not.toBeInTheDocument();
    await expect.element(page.getByText('No rooms in this group yet.')).toBeVisible();
    await getByRole('textbox').fill('  board  ');
    await getByRole('radio', { name: 'Joined', exact: true }).click();
    await expect.element(getByRole('heading', { name: /Art/ })).not.toBeInTheDocument();
    await expect.element(getByRole('button', { name: 'New room', exact: true })).toBeVisible();
    await expect.element(page.getByText('No rooms match your filter.')).toBeVisible();
    for (const name of ['Not joined', 'All']) {
      await getByRole('radio', { name, exact: true }).click();
      await expect
        .element(getByRole('button', { name: 'New room in Art' }))
        .toHaveAccessibleDescription('No rooms match. New room uses “board” as the name.');
    }
    await getByRole('button', { name: 'New room in Art' }).click();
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

  it('renders a row per non-archived room with a Join button when not joined', () => {
    const { container } = render(Harness, {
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

  it('renders "Joined" for rooms in the joined membership set', () => {
    const { container } = render(Harness, {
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

    const joinedRow = [...container.querySelectorAll('li')].find((item) =>
      item.textContent?.includes('r1')
    ) as HTMLElement;
    // A joined row opens the room, so it shows the interactive surface.
    expect(joinedRow.className).toContain('selectable-list-item');
  });

  it('renders universal joined rooms without a leave action', () => {
    const { container } = render(Harness, {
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

  it('does not treat listable non-member rooms as joined', () => {
    const { container } = render(Harness, {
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

  it('links joined rooms to their room route and leaves non-joined rooms as non-links', () => {
    const { container } = render(Harness, {
      props: {
        initialRooms: [room('r1'), room('r2')],
        joinedRooms: [joined('r1')],
        roomGroups: null
      }
    });
    flushSync();

    const items = [...container.querySelectorAll('li')];
    const joinedItem = items.find((li) => li.textContent?.includes('r1'))!;
    const unjoinedItem = items.find((li) => li.textContent?.includes('r2'))!;

    // Joined row: name is rendered inside an <a> pointing at the room route.
    const link = joinedItem.querySelector('a');
    expect(link).not.toBeNull();
    expect(link!.getAttribute('href')).toBe('/chat/-/r1');
    expect(link!.textContent).toContain('r1');

    // Non-joined row: no link wrapping the label.
    expect(unjoinedItem.querySelector('a')).toBeNull();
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
    const { container, rerender } = render(Harness, { initialRooms: [invitedRoom] });
    await expect.element(page.getByText('Invited', { exact: true })).toBeVisible();
    const link = container.querySelector('a');
    expect(link?.getAttribute('href')).toBe('/chat/-/private');
    expect(findButton(container, 'Join')).toBeUndefined();
    // Canonical expiry or handling removes the invitation from the room view.
    await rerender({ initialRooms: [room('private', { viewerCanJoinRoom: false })] });
    await expect.element(page.getByText('Restricted', { exact: true })).toBeVisible();
    expect(container.querySelector('a')).toBeNull();
    expect(container.textContent).not.toContain('Invited');
  });

  it('renders "Restricted" for rooms the viewer cannot join', () => {
    const { container } = render(Harness, {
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
    render(Harness, {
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
    const { container } = render(Harness, {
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

  it('widens the status column for long translations instead of overflowing', async () => {
    await loadLocaleMessages('ru-RU');
    try {
      const { container } = render(Harness, {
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

  it('shows the empty state when there are no visible rooms', () => {
    const { container } = render(Harness, {
      props: {
        initialRooms: [],
        joinedRooms: [],
        roomGroups: null
      }
    });
    flushSync();

    expect(container.textContent).toContain('No rooms in this server yet');
  });

  it('groups rooms by section when a layout is provided', () => {
    const { container } = render(Harness, {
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
    expect(list.querySelector('bdi')?.textContent).toBe('general');
  });

  // -- "Join all" group action -----------------------------------------------

  it('renders "Join all" on a group card with at least one joinable, non-joined room', () => {
    const { container } = render(Harness, {
      props: {
        initialRooms: [room('a'), room('b')],
        joinedRooms: [],
        roomGroups: [
          { id: 'g1', name: 'Group One', viewerCanManageGroup: false, roomIds: ['a', 'b'] }
        ]
      }
    });
    flushSync();
    expect(findButton(container, 'Join all')).toBeDefined();
  });

  it('hides "Join all" when every room in the group is already joined', () => {
    const { container } = render(Harness, {
      props: {
        initialRooms: [room('a'), room('b')],
        joinedRooms: [joined('a'), joined('b')],
        roomGroups: [
          { id: 'g1', name: 'All Joined', viewerCanManageGroup: false, roomIds: ['a', 'b'] }
        ]
      }
    });
    flushSync();
    expect(findButton(container, 'Join all')).toBeUndefined();
  });

  it('hides "Join all" when no room in the group is joinable', () => {
    const { container } = render(Harness, {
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
    expect(findButton(container, 'Join all')).toBeUndefined();
  });

  it('clicking "Join all" calls directory.joinGroup with the group ID', async () => {
    // Spy on the store prototype so the harness's own instance picks it up.
    const spy = vi
      .spyOn(RoomDirectoryStore.prototype, 'joinGroup')
      .mockResolvedValue({ ok: true, joinedRoomIds: ['a'] });

    const { container } = render(Harness, {
      props: {
        initialRooms: [room('a'), room('b')],
        joinedRooms: [joined('b')],
        roomGroups: [{ id: 'g1', name: 'Mixed', viewerCanManageGroup: false, roomIds: ['a', 'b'] }]
      }
    });
    flushSync();

    const btn = findButton(container, 'Join all');
    expect(btn).toBeDefined();
    btn!.click();

    expect(spy).toHaveBeenCalledWith('g1');
  });

  // Filter is bound via bind:value; this confirms the search-match derivation
  // wires through to the rendered list.
  it('filters by search query (case-insensitive, matches name or description)', async () => {
    const { container } = render(Harness, {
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
    const { container } = render(Harness, {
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
    render(Harness, {
      props: { initialRooms: [room('general')], joinedRooms: [], roomGroups: null }
    });

    await page.getByRole('radio', { name: 'Joined', exact: true }).click();
    await expect.element(page.getByText("You haven't joined any rooms yet.")).toBeVisible();
  });

  it('labels only new rooms that the viewer has not joined', () => {
    const now = new Date().toISOString();
    const { container } = render(Harness, {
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
  it.each([false, true])('shows loading instead of empty copy (overview=%s)', async (overview) => {
    const { getByRole } = render(Harness, { initialRooms: [], overview, loading: true });
    await expect.element(getByRole('status')).toBeVisible();
    await expect.element(page.getByText('No rooms in this server yet.')).not.toBeInTheDocument();
  });

  it.each([true, false])(
    'recovers focus when a focused creation action disappears (toolbar=%s)',
    async (toolbar) => {
      const { getByRole, rerender } = render(Harness, {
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

  it('orders rows by name, labels actions and exposes only supplied counts and joined calls', async () => {
    const { getByRole, container } = render(Harness, {
      initialRooms: [
        room('zoo', { memberCount: 0, description: 'ideas' }),
        room('art', { format: RoomFormat.CALL, memberCount: 1 }),
        room('closed', { viewerCanJoinRoom: false })
      ],
      joinedRooms: [joined('art')],
      activeCallId: 'art',
      roomGroups: [{ ...directoryGroup('Fun', true), roomIds: ['zoo', 'art', 'closed'] }]
    });
    expect([...container.querySelectorAll('li bdi')].map((e) => e.textContent)).toEqual([
      'art',
      'closed',
      'zoo'
    ]);
    for (const name of [
      'Join all rooms in Fun',
      'New room in Fun',
      'Joined: leave art',
      'Join zoo'
    ])
      await expect.element(getByRole('button', { name })).toBeVisible();
    expect(container.querySelector('[data-testid="active-call-pulse-icon"]')).not.toBeNull();
    expect(container.querySelector('[title="1 member"]')).not.toBeNull();
    expect(container.querySelector('[title="0 members"]')).not.toBeNull();
    expect(container.querySelectorAll('li')[1].textContent).not.toContain('·');
  });

  it('keeps the Overview link in the empty panel after joining every room', async () => {
    const { getByRole } = render(Harness, {
      overview: true,
      initialRooms: [room('general')],
      joinedRooms: [joined('general')]
    });
    await expect
      .element(getByRole('link', { name: 'Show all rooms' }))
      .toHaveAttribute('href', '/chat/-/rooms');
    await expect.element(page.getByText("You've joined every room you can join.")).toBeVisible();
    await expect.element(getByRole('textbox')).not.toBeInTheDocument();
  });

  it('ranks five actionable rooms and holds a joined row in place for one Overview visit', async () => {
    const invite = {
      id: 'i',
      senderId: 's',
      expiresAt: new Date('2099-01-01'),
      viewerCanAccept: true
    };
    const initialRooms = [
      room('old', { memberCount: 10 }),
      room('large', { memberCount: 40 }),
      room('hidden', { viewerCanJoinRoom: false }),
      room('joined'),
      room('universal', { isUniversal: true }),
      room('invite', { viewerInvitation: invite, viewerCanJoinRoom: false }),
      room('also-invited', { viewerInvitation: invite }),
      room('recent', { createdAt: new Date(Date.now() - 10000).toISOString() }),
      room('latest', { createdAt: new Date().toISOString() })
    ];
    const { getByRole, container, rerender } = render(Harness, {
      initialRooms,
      overview: true,
      joinedRooms: [joined('joined')]
    });
    const names = () => [...container.querySelectorAll('li bdi')].map((e) => e.textContent);
    const order = ['also-invited', 'invite', 'latest', 'recent', 'large'];
    expect(names()).toEqual(order);
    await expect.element(getByRole('heading', { name: 'Rooms to join (6)' })).toBeVisible();
    await getByRole('button', { name: 'Join latest' }).click();
    await expect.element(getByRole('heading', { name: 'Rooms to join (5)' })).toBeVisible();
    await expect.element(getByRole('link', { name: 'latest' })).toHaveFocus();
    expect(names()).toEqual(order);
    await rerender({ overview: false });
    await rerender({ overview: true });
    expect(names()).toEqual(['also-invited', 'invite', 'recent', 'large', 'old']);
  });
});
