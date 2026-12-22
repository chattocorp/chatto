import { beforeAll } from 'vitest';
import { loadLocaleMessages } from '$lib/i18n/messages';

// Standalone management components do not run the route catalog loader.
beforeAll(() => loadLocaleMessages('en-GB'));

import { beforeEach, describe, it, expect, vi } from 'vitest';
import { flushSync } from 'svelte';
import { render } from 'vitest-browser-svelte';
import { goto } from '$app/navigation';
import { q } from '$lib/test-utils';
import type { AdminRoomLayoutAPI } from '$lib/api/adminRoomLayout';
import type { RoomCommandAPI } from '@chatto/client/api/rooms';
import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
import {
  AdminRoomLayoutStore,
  type AdminRoomGroup,
  type AdminRoomInfo
} from '$lib/state/server/adminRoomLayout';
import AdminRoomLayoutEditor from './AdminRoomLayoutEditor.svelte';

const { roomCreationMocks } = vi.hoisted(() => ({
  roomCreationMocks: {
    createRoom: vi.fn(),
    joinRoom: vi.fn()
  }
}));

vi.mock('$lib/state/server/scope.svelte', () => ({
  useServerScope: () => ({
    store: {
      onRoomAccessLost: () => () => {},
      serverInfo: { supportsPrivateRooms: false },
      permissions: { canManageServer: true },
      ensureRoomAvailable: vi.fn()
    },
    connection: {
      getAPI: (factory: (config: never) => unknown) => factory({} as never)
    },
    isCurrent: () => true
  })
}));

vi.mock('@chatto/client/api/rooms', () => ({
  createRoomCommandAPI: () => ({
    createRoom: roomCreationMocks.createRoom,
    joinRoom: roomCreationMocks.joinRoom
  })
}));

vi.mock('$app/navigation', () => ({
  afterNavigate: vi.fn(),
  beforeNavigate: vi.fn(),
  disableScrollHandling: vi.fn(),
  goto: vi.fn(),
  invalidate: vi.fn(),
  invalidateAll: vi.fn(),
  onNavigate: vi.fn(),
  preloadCode: vi.fn(),
  preloadData: vi.fn(),
  pushState: vi.fn(),
  replaceState: vi.fn()
}));

vi.mock('$app/paths', () => ({
  assets: '',
  base: '',
  resolve: (path: string, params?: Record<string, string>) =>
    path
      .replace('[serverId]', params?.serverId ?? '')
      .replace('[groupId]', params?.groupId ?? '')
      .replace('[roomId]', params?.roomId ?? '')
}));

vi.mock('svelte-dnd-action', () => ({
  dndzone: () => ({
    update: vi.fn(),
    destroy: vi.fn()
  }),
  dragHandleZone: () => ({
    update: vi.fn(),
    destroy: vi.fn()
  }),
  dragHandle: () => ({
    destroy: vi.fn()
  })
}));

function room(id: string, overrides: Partial<AdminRoomInfo> = {}): AdminRoomInfo {
  return {
    id,
    name: overrides.name ?? id,
    description: overrides.description ?? null,
    archived: overrides.archived ?? false,
    isUniversal: overrides.isUniversal ?? false,
    slowModeSeconds: overrides.slowModeSeconds ?? 0,
    threadingMode: overrides.threadingMode ?? RoomThreadingMode.ENABLED
  };
}

function group(id: string, rooms: AdminRoomInfo[], name = id): AdminRoomGroup {
  return {
    id,
    name,
    canCreateRoom: true,
    rooms,
    items: rooms.map((room) => ({ id: `room:${room.id}`, kind: 'room', room }))
  };
}

function roomAPI(): Pick<RoomCommandAPI, 'updateRoom' | 'archiveRoom' | 'unarchiveRoom'> {
  return {
    updateRoom: vi.fn().mockResolvedValue(null),
    archiveRoom: vi.fn().mockResolvedValue(null),
    unarchiveRoom: vi.fn().mockResolvedValue(null)
  };
}

function makeLayout(): AdminRoomLayoutStore {
  const layoutAPI = {
    getRoom: vi.fn().mockResolvedValue(null),
    getRoomGroup: vi.fn().mockResolvedValue(null),
    listRoomGroups: vi.fn().mockResolvedValue([]),
    createRoomGroup: vi.fn().mockResolvedValue(null),
    updateRoomGroup: vi.fn().mockResolvedValue(null),
    deleteRoomGroup: vi.fn().mockResolvedValue(true),
    reorderRoomGroups: vi.fn().mockResolvedValue([]),
    moveRoomGroup: vi.fn().mockResolvedValue([]),
    moveSidebarItem: vi.fn().mockResolvedValue(null),
    moveRoomToGroup: vi.fn().mockResolvedValue(undefined),
    reorderSidebarItemsInGroup: vi.fn().mockResolvedValue(null),
    createSidebarLink: vi.fn().mockResolvedValue(null),
    updateSidebarLink: vi.fn().mockResolvedValue(null),
    deleteSidebarLink: vi.fn().mockResolvedValue(true),
    moveSidebarLinkToGroup: vi.fn().mockResolvedValue(undefined)
  } satisfies AdminRoomLayoutAPI;
  return new AdminRoomLayoutStore(layoutAPI, roomAPI());
}

function renderEditor(layout: AdminRoomLayoutStore) {
  return render(AdminRoomLayoutEditor, {
    props: { layout, serverSegment: '-' }
  });
}

function buttonByText(container: Element, text: string): HTMLButtonElement {
  const button = [...container.querySelectorAll('button')].find((b) =>
    b.textContent?.includes(text)
  );
  if (!(button instanceof HTMLButtonElement)) {
    throw new Error(`button not found: ${text}`);
  }
  return button;
}

function fill(input: HTMLInputElement | HTMLTextAreaElement, value: string) {
  input.value = value;
  input.dispatchEvent(new Event('input', { bubbles: true }));
  flushSync();
}

beforeEach(() => {
  vi.clearAllMocks();
  roomCreationMocks.createRoom.mockResolvedValue({ id: 'new-room' });
  roomCreationMocks.joinRoom.mockResolvedValue(null);
});

describe('AdminRoomLayoutEditor', () => {
  it('renders loading, error, empty, and populated states from the layout store', async () => {
    const loading = makeLayout();
    loading.isRefreshing = true;
    const loadingRender = renderEditor(loading);
    expect(q(loadingRender.container, '[data-loading-dots][aria-busy="true"]')).not.toBeNull();

    const error = makeLayout();
    error.error = new Error('Server not found');
    const errorRender = renderEditor(error);
    expect(errorRender.container.textContent).toContain('Server not found');

    const empty = makeLayout();
    empty.initialized = true;
    const emptyRender = renderEditor(empty);
    expect(emptyRender.container.textContent).toContain('No room groups yet');

    const populated = makeLayout();
    populated.initialized = true;
    populated.groups = [
      group('g1', [room('r1', { name: 'general', description: 'Public room' })], 'Lobby')
    ];
    const populatedRender = renderEditor(populated);
    expect(populatedRender.container.textContent).toContain('Lobby');
    expect(populatedRender.container.textContent).toContain('general');
    expect(populatedRender.container.textContent).toContain('Public room');

    const panel = q(populatedRender.container, '[data-panel]') as HTMLElement;
    expect(q(panel, 'h2')?.textContent).toMatch(/^\s*Lobby\s*\(1\)\s*$/);
    expect(q(panel, 'h2 [role="button"]')).toBeNull();
    const roomDragHandle = populatedRender.container.querySelector(
      '[aria-label="Drag to reorder room"]'
    ) as HTMLElement;
    expect(roomDragHandle.className).toContain('icon-[uil--draggabledots]');
    expect(roomDragHandle.className).toContain('cursor-grab');
  });

  it('names universal rooms and marks archived rooms', () => {
    const layout = makeLayout();
    layout.initialized = true;
    layout.groups = [
      group('g1', [
        room('r1', { name: 'announcements', isUniversal: true }),
        room('r2', { name: 'old-room', archived: true })
      ])
    ];
    const { container } = renderEditor(layout);

    const row = (name: string) =>
      [...container.querySelectorAll('.selectable-list-item')].find((element) =>
        element.textContent?.includes(name)
      );
    expect(row('announcements')?.querySelector('[role="img"][aria-label]')).not.toBeNull();
    expect(row('old-room')?.querySelector('[role="img"][aria-label]')).toBeNull();
    expect(row('old-room')?.textContent).toContain('Archived');
    expect(row('old-room')?.querySelector('[title="Unarchive Room"]')).not.toBeNull();
  });

  it('opens the create-group dialog and delegates submission to the layout store', async () => {
    const layout = makeLayout();
    layout.initialized = true;
    layout.groups = [group('g1', [], 'Lobby')];
    const createGroup = vi.spyOn(layout, 'createGroup').mockResolvedValue({
      ok: true,
      group: group('g2', [], 'Projects')
    });
    const { container } = renderEditor(layout);

    buttonByText(container, 'New Group').click();
    flushSync();
    fill(q(container, '#new-group-name') as HTMLInputElement, 'Projects');
    buttonByText(container, 'Create Group').click();

    await vi.waitFor(() => {
      expect(createGroup).toHaveBeenCalledWith('Projects');
    });
  });

  it('opens the room edit page from the room edit action without showing a dialog', async () => {
    const layout = makeLayout();
    layout.initialized = true;
    layout.groups = [group('g1', [room('r1', { name: 'general' })], 'Lobby')];
    const { container } = renderEditor(layout);

    const edit = container.querySelector('[title="Edit room"]');
    if (!(edit instanceof HTMLButtonElement)) throw new Error('edit button not found');
    edit.click();

    expect(goto).toHaveBeenCalledWith('/chat/-/manage/rooms/r1');
    expect(container.querySelector('#edit-room-name')).toBeNull();
    expect(container.querySelector('[role="dialog"]')).toBeNull();
  });

  it('offers settings and opens the new room on request', async () => {
    const layout = makeLayout();
    layout.initialized = true;
    layout.groups = [group('g1', [], 'Lobby')];
    const { container } = renderEditor(layout);

    buttonByText(container, 'New room').click();
    flushSync();
    fill(q(container, '#room-name') as HTMLInputElement, 'Design systems');
    (q(container, 'button[type=submit]') as HTMLButtonElement).click();

    await vi.waitFor(() => {
      expect(roomCreationMocks.createRoom).toHaveBeenCalledWith({
        name: 'Design systems',
        description: null,
        groupId: 'g1',
        universal: false,
        private: false,
        threadingMode: RoomThreadingMode.ENABLED
      });
      expect(container.textContent).toContain('#Design systems is ready');
      expect(container.textContent).not.toContain('Server admins can change these permissions.');
    });
    expect(goto).not.toHaveBeenCalled();
    expect(buttonByText(container, 'Open room settings')).toBeEnabled();
    (q(container, 'button[type=submit]') as HTMLButtonElement).click();
    expect(goto).toHaveBeenCalledWith('/chat/-/new-room');
  });

  it('opens the room-group edit page from the group edit action without showing a dialog', async () => {
    const layout = makeLayout();
    layout.initialized = true;
    layout.groups = [group('g1', [], 'Lobby')];
    const { container } = renderEditor(layout);

    const edit = container.querySelector('[title="Rename group"]');
    if (!(edit instanceof HTMLButtonElement)) throw new Error('edit button not found');
    edit.click();

    expect(goto).toHaveBeenCalledWith('/chat/-/manage/room-groups/g1');
    expect(container.querySelector('#edit-group-name')).toBeNull();
    expect(container.querySelector('[role="dialog"]')).toBeNull();
  });
});
