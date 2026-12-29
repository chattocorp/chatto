import { Code, ConnectError } from '@connectrpc/connect';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { AdminUserService } from '@chatto/api-types/admin/v1/members_connect';
import { RoleService } from '@chatto/api-types/api/v1/roles_connect';
import { mockService } from '@chatto/client/testing/fakeServer';
import { RealtimeProjectionUpdate } from '@chatto/client/realtime/eventBus';
import { flushSync } from 'svelte';
import { render } from 'vitest-browser-svelte';
import { ListRoomGroupsResponse, RoomGroup } from '@chatto/api-types/api/v1/room_directory_pb';
import { RealtimeResourceUpdate } from '@chatto/client/api/realtimeResources';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { setReactiveLocale } from '$lib/i18n/state.svelte';
import { adminQueryKeys } from '$lib/query/admin';
import { queryClient } from '$lib/query/client';
import { createTestServerScope } from '$lib/test-utils/serverScope.svelte';

const mocks = vi.hoisted(() => ({
  getRoomGroup: vi.fn(),
  listRooms: vi.fn(),
  deleteGroup: vi.fn(),
  getOrder: vi.fn(),
  getLayout: vi.fn(),
  listGroups: vi.fn(),
  move: vi.fn(),
  createLink: vi.fn(),
  updateLink: vi.fn(),
  updateRoomGroup: vi.fn(),
  refreshLayout: vi.fn(),
  projectionHandlers: [] as Array<(event: RealtimeProjectionUpdate) => void>,
  success: vi.fn(),
  error: vi.fn(),
  goto: vi.fn(),
  beforeNavigate: vi.fn()
}));

// Page titles are tested separately from this page's partial route/server fixtures.
// The store mock also carries the frontend UI state of its server.
vi.mock(
  '$lib/state/server/serverUi',
  async () => (await import('$lib/test-utils/serverUiMock')).serverUiIsStore
);

vi.mock('$lib/render/pageTitle', () => ({ formatPageTitle: () => 'Chatto' }));

vi.mock('$app/state', () => ({
  page: {
    get params() {
      return { groupId: routeGroupId };
    },
    get route() {
      return { id: routeId };
    }
  }
}));

vi.mock('$app/navigation', async (importOriginal) => ({
  ...(await importOriginal<typeof import('$app/navigation')>()),
  goto: mocks.goto,
  beforeNavigate: mocks.beforeNavigate
}));

vi.mock('$lib/hooks', () => ({
  useProjectionEvent: (handler: (event: RealtimeProjectionUpdate) => void) => {
    mocks.projectionHandlers.push(handler);
  }
}));

vi.mock(
  '$lib/state/server/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

vi.mock('@chatto/client/api/roomDirectory', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@chatto/client/api/roomDirectory')>()),
  createRoomDirectoryAPI: () => ({ listRooms: mocks.listRooms, getRoomGroup: mocks.getOrder })
}));

vi.mock('$lib/api/adminRoomLayout', () => ({
  createAdminRoomLayoutAPI: ({ serverId }: { serverId: string }) => ({
    getRoomGroup: (groupId: string, options?: { signal?: AbortSignal }) =>
      mocks.getRoomGroup(serverId, groupId, options),
    getRoomGroupLayout: mocks.getLayout,
    listRoomGroups: mocks.listGroups,
    deleteRoomGroup: mocks.deleteGroup,
    moveSidebarItem: mocks.move,
    createSidebarLink: mocks.createLink,
    updateSidebarLink: mocks.updateLink,
    updateRoomGroup: (input: unknown) => mocks.updateRoomGroup(serverId, input)
  })
}));

vi.mock('$lib/components/rbac/PermissionMatrix.svelte', async () => ({
  default: (await import('../../rooms/[roomId]/RoomManagementPagePermissionMatrixMock.svelte'))
    .default
}));

vi.mock('$lib/ui/toast', () => ({
  toast: { success: mocks.success, error: mocks.error }
}));

import RoomGroupPage from './RoomGroupPageTest.svelte';

let routeGroupId = $state('group-a');
let routeId = $state('/chat/[serverId]/manage/room-groups/[groupId]');

function managedGroup(name: string, groupId = routeGroupId) {
  return {
    group: {
      id: groupId,
      name,
      description: 'Description',
      canCreateRoom: true,
      rooms: [],
      items: []
    },
    canManageGroup: true,
    canManagePermissions: true
  };
}

async function settle(): Promise<void> {
  await Promise.resolve();
  await Promise.resolve();
  await Promise.resolve();
  flushSync();
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((resolvePromise) => {
    resolve = resolvePromise;
  });
  return { promise, resolve };
}

function dispatchGroups(groupIds: string[]): void {
  const event = new RealtimeProjectionUpdate({
    resource: new RealtimeResourceUpdate({
      resource: {
        case: 'roomGroups',
        value: new ListRoomGroupsResponse({
          groups: groupIds.map((id) => new RoomGroup({ id, name: id }))
        })
      }
    })
  });
  for (const handler of mocks.projectionHandlers) handler(event);
}

describe('room-group management query lifecycle', () => {
  beforeEach(async () => {
    queryClient.clear();
    vi.clearAllMocks();
    mocks.projectionHandlers = [];
    routeGroupId = 'group-a';
    routeId = '/chat/[serverId]/manage/room-groups/[groupId]';
    createTestServerScope({
      serverId: 'server-a',
      store: {
        navigation: { rooms: [], roomGroups: [] },
        adminRoomLayout: { refresh: mocks.refreshLayout, pendingMoves: new Map() }
      }
    });
    mocks.listRooms.mockResolvedValue([]);
    mocks.getLayout.mockRejectedValue(new ConnectError('old server', Code.Unimplemented));
    mocks.getRoomGroup.mockResolvedValue(managedGroup('Lobby'));
    mocks.updateRoomGroup.mockResolvedValue(managedGroup('Projects').group);
    mocks.refreshLayout.mockResolvedValue(undefined);
    await loadLocaleMessages('en-GB');
    setReactiveLocale('en-GB');
  });

  function enableRoleAssignments(inspect = false) {
    const users = mockService(AdminUserService);
    const roles = mockService(RoleService);
    users.listRoleAssignments.mockReturnValue({ assignments: [] });
    roles.listRoles.mockReturnValue({ roles: [] });
    createTestServerScope({
      serverId: 'server-a',
      serverInfo: { supportsScopedRoleAssignments: true },
      permissions: { canAdminManageRoles: inspect },
      routes: (router) => router.service(AdminUserService, users).service(RoleService, roles),
      store: {
        navigation: { rooms: [], roomGroups: [] },
        roomList: { rooms: [], roomGroups: [] },
        projection: { rooms: new Map(), roomGroups: [], users: {} },
        adminRoomLayout: { refresh: mocks.refreshLayout, pendingMoves: new Map() }
      }
    });
  }

  it('opens Roles for an assigner without group management access', async () => {
    enableRoleAssignments();
    routeId += '/roles';
    mocks.getRoomGroup.mockRejectedValue(new ConnectError('denied', Code.PermissionDenied));
    const view = render(RoomGroupPage);
    await expect.element(view.getByRole('combobox')).toBeVisible();
    expect(mocks.goto).not.toHaveBeenCalled();
  });

  it('keeps the retry action for a failed group read when Roles is available', async () => {
    enableRoleAssignments(true);
    mocks.getRoomGroup.mockRejectedValue(new ConnectError('unavailable', Code.Unavailable));
    const view = render(RoomGroupPage);
    await expect.element(view.getByRole('button', { name: 'Try again' })).toBeVisible();
  });

  it('keeps a role manager without room.manage on Roles', async () => {
    enableRoleAssignments(true);
    routeId += '/roles';
    mocks.getRoomGroup.mockResolvedValue({ ...managedGroup('Lobby'), canManageGroup: false });
    const view = render(RoomGroupPage);
    await expect.element(view.getByRole('link', { name: 'Roles' })).toBeVisible();
    expect(mocks.goto).not.toHaveBeenCalled();
  });

  it('renders routed tabs and mounts only the selected section', async () => {
    const { container } = render(RoomGroupPage);
    await settle();
    const selected = () => container.querySelector('nav a[aria-current="page"]');
    expect(selected()?.textContent).toContain('General');
    const permissions = [...container.querySelectorAll('nav a')].find((link) =>
      link.textContent?.includes('Permissions')
    )!;
    expect(permissions.getAttribute('href')).toContain('/room-groups/group-a/permissions');
    expect(container.querySelector('[data-testid="permission-matrix"]')).toBeNull();
    routeId += '/permissions';
    await settle();
    expect(selected()?.textContent).toContain('Permissions');
    expect(container.querySelector('#room-group-settings-name')).toBeNull();
    expect(container.querySelector('[data-testid="permission-matrix"]')).not.toBeNull();
    expect(mocks.getRoomGroup).toHaveBeenCalledOnce();
  });

  it('opens Layout for group managers without loading the server-wide layout', async () => {
    routeId += '/layout';
    const { container } = render(RoomGroupPage);
    await settle();
    expect(container.querySelector('nav [aria-current]')?.textContent).toContain('Layout');
    expect(container.textContent).toContain('New link');
    expect(container.textContent).not.toContain('New room');
    expect(mocks.refreshLayout).not.toHaveBeenCalled();
  });

  it('uses the complete layout even when the sidebar is empty and gates archived actions by room', async () => {
    routeId += '/layout';
    mocks.getLayout.mockResolvedValue({
      ...managedGroup('Lobby').group,
      items: [
        {
          kind: 'room',
          id: 'room:private',
          room: { id: 'private', name: 'Private' },
          manageable: false
        },
        {
          kind: 'room',
          id: 'room:old',
          room: { id: 'old', name: 'Old', archived: true },
          manageable: true
        },
        {
          kind: 'room',
          id: 'room:denied',
          room: { id: 'denied', name: 'Denied', archived: true },
          manageable: false
        }
      ]
    });
    const view = render(RoomGroupPage);
    await expect.element(view.getByRole('button', { name: 'Unarchive room #Old' })).toBeVisible();
    expect(view.container.textContent).toContain('Denied');
    expect(view.container.textContent).toContain('Private');
    expect(view.container.querySelector('[aria-label="Unarchive room #Denied"]')).toBeNull();
    expect(mocks.listRooms).not.toHaveBeenCalled();
    expect(mocks.listGroups).not.toHaveBeenCalled();
  });

  it('uses archived directory hints for older server-wide lists and keeps missing hints closed', async () => {
    routeId += '/layout';
    createTestServerScope({
      serverId: 'server-a',
      serverInfo: { supportsRoomGroupLayout: false },
      store: {
        permissions: { canManageRooms: true },
        navigation: { rooms: [], roomGroups: [] },
        adminRoomLayout: { pendingMoves: new Map() }
      }
    });
    mocks.listGroups.mockResolvedValue([
      {
        ...managedGroup('Lobby').group,
        items: [
          {
            kind: 'room',
            id: 'room:archived',
            room: { id: 'archived', name: 'Archived private', archived: true }
          },
          { kind: 'room', id: 'room:known', room: { id: 'known', name: 'Known', archived: true } }
        ]
      }
    ]);
    mocks.listRooms.mockResolvedValue([{ id: 'known', groupId: 'group-a', canManageRoom: true }]);
    const view = render(RoomGroupPage);
    await expect.element(view.getByRole('button', { name: 'Unarchive room #Known' })).toBeVisible();
    expect(view.container.textContent).toContain('Archived private');
    expect(
      view.container.querySelector('[aria-label="Unarchive room #Archived private"]')
    ).toBeNull();
    expect(mocks.getLayout).not.toHaveBeenCalled();
    expect(mocks.listRooms).toHaveBeenCalledOnce();
  });

  it('does not replace a successful empty layout with the directory', async () => {
    mocks.getLayout.mockResolvedValue(managedGroup('Lobby').group);
    const { view } = openLayout();
    await expect.element(view.getByRole('button', { name: 'New link' })).toBeVisible();
    expect(view.container.textContent).not.toContain('Docs');
    expect(mocks.listRooms).not.toHaveBeenCalled();
  });

  it.each([Code.PermissionDenied, Code.NotFound, Code.DeadlineExceeded])(
    'does not fall back on error %s',
    async (code) => {
      mocks.getLayout.mockRejectedValue(new ConnectError('layout unavailable', code));
      const { view } = openLayout();
      await vi.waitFor(() => expect(view.container.textContent).toContain('Try again'), {
        timeout: 3000
      });
      expect(mocks.listRooms).not.toHaveBeenCalled();
      expect(mocks.listGroups).not.toHaveBeenCalled();
      expect(view.container.textContent).not.toContain('Docs');
    }
  );

  it('ignores a late response from before a layout event even without a sidebar change', async () => {
    const pending = deferred<unknown>();
    const row = (label: string) => ({
      ...managedGroup('Lobby').group,
      items: [{ kind: 'link', id: 'link:docs', link: { id: 'docs', label, url: '/docs' } }]
    });
    mocks.getLayout.mockReturnValueOnce(pending.promise).mockResolvedValue(row('Current'));
    const { view } = openLayout();
    await vi.waitFor(() => expect(mocks.getLayout).toHaveBeenCalledOnce());
    const { queryCaches } = await import('$lib/query/cacheRegistry');
    queryCaches.server!.refreshRoomLayouts('server-a');
    await vi.waitFor(() => expect(view.container.textContent).toContain('Current'));
    pending.resolve(row('Stale'));
    await settle();
    expect(view.container.textContent).not.toContain('Stale');
  });

  function openLayout() {
    routeId += '/layout';
    const items = [
      { id: 'room:one', type: 'room', roomId: 'one' },
      { id: 'link:docs', type: 'link', link: { id: 'docs', label: 'Docs', url: '/docs' } }
    ];
    const navigation = $state({
      rooms: [{ id: 'one', name: 'First', viewerCanManageRoom: true }],
      roomGroups: [{ id: 'group-a', viewerCanManageGroup: true, items }]
    });
    const { scope } = createTestServerScope({
      serverId: 'server-a',
      store: {
        navigation,
        adminRoomLayout: { refresh: mocks.refreshLayout, pendingMoves: new Map() }
      }
    });
    const view = render(RoomGroupPage);
    return {
      view,
      scope,
      refresh() {
        navigation.rooms = [{ ...navigation.rooms[0], name: 'Updated' }];
        navigation.roomGroups = [{ ...navigation.roomGroups[0], items: structuredClone(items) }];
      }
    };
  }

  it('validates new links before submission and counts UTF-8 bytes after normalisation', async () => {
    const { view } = openLayout();
    await view.getByRole('button', { name: 'New link' }).click();
    const label = view.getByLabelText('Label');
    const url = view.getByLabelText('URL');
    const create = view.getByRole('button', { name: 'Create link' });
    await expect.element(create).toBeDisabled();
    await expect.element(label).not.toHaveAttribute('aria-invalid');
    await expect.element(url).not.toHaveAttribute('aria-invalid');
    await label.fill('Docs');
    for (const value of [
      'not a url',
      '//example.org',
      '/\\example.org',
      'ftp://example.org',
      'https:///docs',
      '/bad%zz'
    ]) {
      await url.fill(value);
      await expect.element(create).toBeDisabled();
      await expect
        .element(url)
        .toHaveAccessibleDescription('Enter an HTTP or HTTPS URL or a path like /docs.');
    }
    const host = 'example.org/' + 'é'.repeat(1014);
    await url.fill(host + 'a');
    await expect.element(create).toBeDisabled();
    await expect.element(url).toHaveAccessibleDescription('Use at most 2048 bytes.');
    for (const value of ['http://example.org', '/docs and help', '  ' + host + '  ']) {
      await url.fill(value);
      await expect.element(create).toBeEnabled();
      await expect.element(url).not.toHaveAttribute('aria-invalid');
    }
    await label.fill('   ');
    await expect.element(create).toBeDisabled();
    await expect.element(label).toHaveAttribute('aria-invalid', 'true');
    const name = 'é'.repeat(40);
    await label.fill(name + 'a');
    await expect.element(create).toBeDisabled();
    await expect.element(label).toHaveAccessibleDescription('Use at most 80 bytes.');
    expect(mocks.createLink).not.toHaveBeenCalled();
    await label.fill(' ' + name + ' ');
    await create.click();
    expect(mocks.createLink).toHaveBeenCalledWith({
      groupId: 'group-a',
      label: name,
      url: 'https://' + host
    });
  });

  it.each(['create', 'edit'])('rejects links the browser cannot open in %s mode', async (mode) => {
    const { view } = openLayout();
    if (mode === 'edit') {
      await view.getByRole('button', { name: 'Actions for Docs' }).click();
      await view.getByRole('menuitem', { name: 'Edit link' }).click();
    } else {
      await view.getByRole('button', { name: 'New link' }).click();
      await view.getByLabelText('Label').fill('Guide');
    }
    const url = view.getByLabelText('URL');
    const submit = view.getByRole('button', {
      name: mode === 'edit' ? 'Save' : 'Create link',
      exact: true
    });
    for (const address of ['192.168.1.256', 'https://example.org:80800']) {
      await url.fill(address);
      await expect
        .element(url)
        .toHaveAccessibleDescription('Your browser cannot open this address.');
      await expect.element(submit).toBeDisabled();
    }
    await url.fill('https://example.org:8080');
    await expect.element(submit).toBeEnabled();
  });

  it('localises a server validation error and allows the link to be corrected', async () => {
    mocks.updateLink.mockRejectedValueOnce(
      new ConnectError('raw validation error', Code.InvalidArgument)
    );
    const { view } = openLayout();
    await view.getByRole('button', { name: 'Actions for Docs' }).click();
    await view.getByRole('menuitem', { name: 'Edit link' }).click();
    const url = view.getByLabelText('URL');
    const save = view.getByRole('button', { name: 'Save', exact: true });
    await url.fill('https:/docs');
    await expect.element(save).toBeDisabled();
    await expect.element(url).toHaveAttribute('aria-invalid', 'true');
    await url.fill('/help');
    await save.click();
    await expect.element(view.getByText('Check the label and URL.')).toBeVisible();
    expect(mocks.error).not.toHaveBeenCalled();
    await url.fill('/guide');
    await expect.element(view.getByText('Check the label and URL.')).not.toBeInTheDocument();
    await save.click();
    expect(mocks.updateLink).toHaveBeenLastCalledWith({
      linkId: 'docs',
      label: 'Docs',
      url: '/guide'
    });
  });

  it('keeps both link fields while a live room update replaces the rows', async () => {
    const { view, refresh } = openLayout();
    await view.getByRole('button', { name: 'Actions for Docs' }).click();
    await view.getByRole('menuitem', { name: 'Edit link' }).click();
    await view.getByLabelText('Label').fill('Guide');
    await view.getByLabelText('URL').fill('https://example.org/guide');
    refresh();
    await expect.element(view.getByText('Updated')).toBeInTheDocument();
    await view.getByRole('button', { name: 'Save', exact: true }).click();
    expect(mocks.updateLink).toHaveBeenCalledWith({
      linkId: 'docs',
      label: 'Guide',
      url: 'https://example.org/guide'
    });
  });

  it('writes the confirmed mixed order to the complete layout without changing room permissions', async () => {
    const first = {
      kind: 'room',
      id: 'room:one',
      room: { id: 'one', name: 'First' },
      manageable: false
    };
    const docs = {
      kind: 'link',
      id: 'link:docs',
      link: { id: 'docs', label: 'Docs', url: '/docs' }
    };
    const old = {
      kind: 'room',
      id: 'room:old',
      room: { id: 'old', name: 'Old', archived: true },
      manageable: true
    };
    mocks.getLayout.mockResolvedValue({
      ...managedGroup('Lobby').group,
      items: [first, docs, old]
    });
    mocks.move.mockResolvedValueOnce([old.id, docs.id, first.id]);
    const { view, scope } = openLayout();
    await view.getByRole('button', { name: 'Actions for Docs' }).click();
    await view.getByRole('menuitem', { name: 'Move up' }).click();
    await vi.waitFor(() =>
      expect(
        queryClient.getQueryData(adminQueryKeys.roomGroupLayout(scope, 'group-a'))
      ).toMatchObject({
        group: { items: [old, docs, first], rooms: [old.room, first.room] }
      })
    );
    expect(mocks.getOrder).not.toHaveBeenCalled();
  });

  it('bridges the saved relative order until the next live group snapshot', async () => {
    mocks.getOrder.mockResolvedValueOnce({ items: [{ id: 'link:docs' }, { id: 'room:one' }] });
    const { view, refresh } = openLayout();
    await view.getByRole('button', { name: 'Actions for Docs' }).click();
    await view.getByRole('menuitem', { name: 'Move up' }).click();
    await expect
      .element(view.getByRole('list', { name: 'Rooms and links' }))
      .toHaveAttribute('aria-busy', 'false');
    expect(mocks.move).toHaveBeenCalledWith({
      item: { kind: 'link', id: 'docs' },
      before: { kind: 'room', id: 'one' },
      groupId: 'group-a'
    });
    expect(mocks.getOrder).toHaveBeenCalledWith('group-a');
    const first = () =>
      view.container.querySelector('[data-sort-id]')?.getAttribute('data-sort-id');
    expect(first()).toBe('link:docs');
    refresh();
    await vi.waitFor(() => expect(first()).toBe('room:one'));
  });

  it('waits for all previous drops before accepting another move after a tab switch', async () => {
    const first = Promise.withResolvers<void>();
    const second = Promise.withResolvers<void>();
    mocks.move
      .mockReturnValueOnce(first.promise)
      .mockReturnValueOnce(second.promise)
      .mockResolvedValue(undefined);
    mocks.getOrder
      .mockResolvedValueOnce({ items: [{ id: 'link:docs' }, { id: 'room:one' }] })
      .mockResolvedValueOnce({ items: [{ id: 'room:one' }, { id: 'link:docs' }] })
      .mockResolvedValueOnce({ items: [{ id: 'link:docs' }, { id: 'room:one' }] });
    const { view } = openLayout();
    const actions = view.getByRole('button', { name: 'Actions for Docs' });
    const move = async (name: string) => {
      await actions.click();
      await view.getByRole('menuitem', { name }).click();
    };
    await move('Move up');
    await move('Move down');
    expect(mocks.move).toHaveBeenCalledOnce();
    routeId = routeId.replace('/layout', '');
    await expect.element(view.getByRole('button', { name: 'Delete group' })).toBeInTheDocument();
    routeId += '/layout';
    await settle();
    expect(view.container.querySelector('[data-sort-id]')).toBeNull();
    first.resolve();
    await vi.waitFor(() => expect(mocks.move).toHaveBeenCalledTimes(2));
    expect(view.container.querySelector('[data-sort-id]')).toBeNull();
    second.resolve();
    await move('Move up');
    expect(mocks.move).toHaveBeenCalledTimes(3);
    await expect
      .element(view.getByRole('list', { name: 'Rooms and links' }))
      .toHaveAttribute('aria-busy', 'false');
    expect(view.container.querySelector('[data-sort-id]')?.getAttribute('data-sort-id')).toBe(
      'link:docs'
    );
  });

  it('does not report a saved move as failed when only the follow-up read fails', async () => {
    mocks.getOrder.mockRejectedValueOnce(new Error('offline'));
    const { view } = openLayout();
    await view.getByRole('button', { name: 'Actions for Docs' }).click();
    await view.getByRole('menuitem', { name: 'Move up' }).click();
    await expect
      .element(view.getByRole('list', { name: 'Rooms and links' }))
      .toHaveAttribute('aria-busy', 'false');
    expect(mocks.getOrder).toHaveBeenCalledOnce();
    expect(mocks.error).not.toHaveBeenCalled();
  });

  it('removes an open link editor when group management is revoked', async () => {
    const { view } = openLayout();
    await view.getByRole('button', { name: 'Actions for Docs' }).click();
    await view.getByRole('menuitem', { name: 'Edit link' }).click();
    await expect.element(view.getByRole('dialog')).toBeVisible();
    mocks.getRoomGroup.mockResolvedValue(null);
    dispatchGroups(['group-a']);
    await expect.element(view.getByRole('dialog')).not.toBeInTheDocument();
    expect(mocks.updateLink).not.toHaveBeenCalled();
  });

  it('shows only this group’s visible archives and respects room overrides', async () => {
    routeId += '/layout';
    mocks.listRooms.mockResolvedValue([
      { id: 'other', name: 'Other group', groupId: 'group-b', canManageRoom: true },
      { id: 'denied', name: 'Read only', groupId: 'group-a', canManageRoom: false },
      { id: 'allowed', name: 'Manageable', groupId: 'group-a', canManageRoom: true }
    ]);
    const { getByRole, container } = render(RoomGroupPage);
    await expect.element(getByRole('button', { name: 'Unarchive room #Manageable' })).toBeVisible();
    expect(container.textContent).not.toContain('Other group');
    expect(container.textContent).toContain('Read only');
    expect(container.querySelectorAll('[data-handle]')).toHaveLength(0);
    expect(mocks.refreshLayout).not.toHaveBeenCalled();
  });

  it('uses the unnamed private room reference without a channel prefix', async () => {
    routeId += '/layout';
    mocks.listRooms.mockResolvedValue([
      { id: 'private', name: '', isPrivate: true, groupId: 'group-a', canManageRoom: true }
    ]);
    const view = render(RoomGroupPage);
    await expect
      .element(view.getByRole('button', { name: 'Unarchive room Group conversation', exact: true }))
      .toBeVisible();
  });

  it('keeps visible archives after a failed background read but clears them on access loss', async () => {
    routeId += '/layout';
    mocks.listRooms.mockResolvedValue([
      { id: 'old', name: 'Old', groupId: 'group-a', canManageRoom: true }
    ]);
    const view = render(RoomGroupPage);
    const action = view.getByRole('button', { name: 'Unarchive room #Old' });
    await expect.element(action).toBeVisible();
    mocks.listRooms.mockRejectedValueOnce(new ConnectError('not ready', Code.FailedPrecondition));
    dispatchGroups(['group-a']);
    await vi.waitFor(() => expect(mocks.listRooms).toHaveBeenCalledTimes(2));
    await settle();
    await expect.element(action).toBeVisible();
    mocks.listRooms.mockRejectedValueOnce(new ConnectError('denied', Code.PermissionDenied));
    dispatchGroups(['group-a']);
    await expect.element(view.getByText('Could not load archived rooms.')).toBeVisible();
    await expect.element(action).not.toBeInTheDocument();
  });

  it('explains a rejected deletion when the complete layout has no remaining rooms', async () => {
    mocks.getLayout.mockResolvedValue(managedGroup('Lobby').group);
    mocks.deleteGroup.mockRejectedValueOnce(new ConnectError('not empty', Code.FailedPrecondition));
    const view = render(RoomGroupPage);
    await view.getByRole('button', { name: 'Delete group' }).click();
    await view.getByRole('dialog').getByRole('button', { name: 'Delete group' }).click();
    expect(mocks.error).toHaveBeenCalledWith(
      expect.stringContaining('This group still has rooms or links.')
    );
    await expect.element(view.getByRole('dialog')).toBeVisible();
  });

  it('does not claim the group has items when its layout resets during confirmation', async () => {
    const navigation = $state({ rooms: [], roomGroups: [], isInitialLoading: false });
    createTestServerScope({
      serverId: 'server-a',
      store: {
        navigation,
        adminRoomLayout: { refresh: mocks.refreshLayout, pendingMoves: new Map() }
      }
    });
    const view = render(RoomGroupPage);
    await view.getByRole('button', { name: 'Delete group' }).click();
    await expect.element(view.getByRole('dialog')).toBeVisible();
    navigation.isInitialLoading = true;
    await expect.element(view.getByRole('dialog')).not.toBeInTheDocument();
    await expect.element(view.getByRole('button', { name: 'Delete group' })).toBeDisabled();
    expect(mocks.error).not.toHaveBeenCalled();
  });

  it('explains why an open delete confirmation closed when a link arrives', async () => {
    const navigation = $state({
      rooms: [],
      roomGroups: [
        {
          id: 'group-a',
          viewerCanManageGroup: true,
          items: [] as {
            id: string;
            type: string;
            link: { id: string; label: string; url: string };
          }[]
        }
      ]
    });
    createTestServerScope({
      serverId: 'server-a',
      store: {
        navigation,
        adminRoomLayout: { refresh: mocks.refreshLayout, pendingMoves: new Map() }
      }
    });
    const view = render(RoomGroupPage);
    const button = view.getByRole('button', { name: 'Delete group' });
    await button.click();
    await expect.element(view.getByRole('dialog')).toBeVisible();
    navigation.roomGroups[0].items.push({
      id: 'link:docs',
      type: 'link',
      link: { id: 'docs', label: 'Docs', url: '/docs' }
    });
    await expect.element(view.getByRole('dialog')).not.toBeInTheDocument();
    await expect.element(button).toBeDisabled();
    await expect
      .element(view.getByText('You can delete a group only when it has no rooms or links.'))
      .toHaveFocus();
    expect(mocks.error).toHaveBeenCalledWith(
      expect.stringContaining('This group still has rooms or links.')
    );
    navigation.roomGroups[0].items = [];
    await expect.element(button).toBeEnabled();
    await expect.element(view.getByRole('dialog')).not.toBeInTheDocument();
  });

  it('redirects a permission manager away from Layout', async () => {
    routeId += '/layout';
    mocks.getRoomGroup.mockResolvedValue({ ...managedGroup('Lobby'), canManageGroup: false });
    const { container } = render(RoomGroupPage);
    await settle();
    expect(container.textContent).not.toContain('Layout');
    expect(mocks.goto).toHaveBeenCalledWith(expect.stringContaining('/permissions'), {
      replaceState: true
    });
  });
  it('denies Layout without group access', async () => {
    routeId += '/layout';
    mocks.getRoomGroup.mockResolvedValue(null);
    const { container } = render(RoomGroupPage);
    await settle();
    expect(container.textContent).not.toContain('New link');
    expect(container.querySelector('nav')).toBeNull();
  });
  it('opens the permissions section directly', async () => {
    routeId += '/permissions';
    const { container } = render(RoomGroupPage);
    await settle();
    expect(container.querySelector('[data-testid="permission-matrix"]')).not.toBeNull();
    expect(container.querySelector('#room-group-settings-name')).toBeNull();
    expect(mocks.goto).not.toHaveBeenCalled();
  });

  it('redirects permissions-only viewers and hides General', async () => {
    mocks.getRoomGroup.mockResolvedValue({ ...managedGroup('Lobby'), canManageGroup: false });
    const { container } = render(RoomGroupPage);
    await settle();
    expect(container.querySelector('#room-group-settings-name')).toBeNull();
    expect(
      [...container.querySelectorAll('nav a')].some((link) => link.textContent?.includes('General'))
    ).toBe(false);
    expect(mocks.goto).toHaveBeenCalledWith(
      expect.stringContaining('/room-groups/group-a/permissions'),
      { replaceState: true }
    );
  });

  it('keeps a draft on cancellation and resumes the confirmed tab destination', async () => {
    const { container } = render(RoomGroupPage);
    await settle();
    const guard = mocks.beforeNavigate.mock.calls.at(-1)![0];
    const cancel = vi.fn();
    guard({ type: 'link', cancel });
    expect(cancel).not.toHaveBeenCalled();
    const input = container.querySelector('#room-group-settings-name') as HTMLInputElement;
    input.value = 'Local draft';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await settle();
    const destination = new URL(
      'https://example.test/chat/-/manage/room-groups/group-a/permissions?filter=active#permissions'
    );
    const navigation = { type: 'link', cancel, to: { url: destination }, willUnload: false };
    guard(navigation);
    await settle();
    const dialog = document.querySelector('dialog[open]')!;
    expect(dialog.textContent).toContain('You have unsaved changes.');
    [...dialog.querySelectorAll('button')]
      .find((button) => button.textContent?.trim() === 'Cancel')!
      .click();
    await settle();
    expect(input.value).toBe('Local draft');
    expect(mocks.goto).not.toHaveBeenCalled();
    guard(navigation);
    await settle();
    const resumedCancel = vi.fn();
    mocks.goto.mockImplementationOnce(async () =>
      guard({ ...navigation, type: 'goto', cancel: resumedCancel })
    );
    (document.querySelector('dialog[open] button[type="submit"]') as HTMLButtonElement).click();
    await settle();
    expect(mocks.goto).toHaveBeenCalledWith(
      `${destination.pathname}${destination.search}${destination.hash}`
    );
    expect(resumedCancel).not.toHaveBeenCalled();
    expect(mocks.updateRoomGroup).not.toHaveBeenCalled();
    guard({ type: 'leave', cancel });
    expect(cancel).toHaveBeenCalledTimes(3);
  });

  it('resumes a confirmed Back navigation without adding a history entry', async () => {
    const { container } = render(RoomGroupPage);
    await settle();
    const input = container.querySelector('#room-group-settings-name') as HTMLInputElement;
    input.value = 'Local draft';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await settle();
    const historyGo = vi.spyOn(window.history, 'go').mockImplementation(() => {});
    const guard = mocks.beforeNavigate.mock.calls.at(-1)![0];
    const cancel = vi.fn();
    guard({
      type: 'popstate',
      delta: -1,
      cancel,
      to: { url: new URL('https://example.test/chat/-/manage/rooms') },
      willUnload: false
    });
    await settle();
    (document.querySelector('dialog[open] button[type="submit"]') as HTMLButtonElement).click();
    await settle();
    expect(cancel).toHaveBeenCalledOnce();
    expect(historyGo).toHaveBeenCalledWith(-1);
    expect(mocks.goto).not.toHaveBeenCalled();
    historyGo.mockRestore();
  });

  it('allows permission loss to remove a dirty editor and redirect', async () => {
    const { container } = render(RoomGroupPage);
    await settle();
    const input = container.querySelector('#room-group-settings-name') as HTMLInputElement;
    input.value = 'Private draft';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await settle();
    mocks.beforeNavigate.mock.calls.at(-1)![0]({
      type: 'link',
      cancel: vi.fn(),
      to: { url: new URL('https://example.test/chat/-/overview') }
    });
    await settle();
    expect(document.querySelector('dialog[open]')).not.toBeNull();
    mocks.getRoomGroup.mockResolvedValue({ ...managedGroup('Lobby'), canManageGroup: false });
    dispatchGroups(['group-a']);
    await vi.waitFor(() => expect(container.querySelector('#room-group-settings-name')).toBeNull());
    // The guard unmounts with General. Its old beforeNavigate callback is no longer registered.
    expect(mocks.goto).toHaveBeenCalledWith(expect.stringContaining('/permissions'), {
      replaceState: true
    });
    expect(document.querySelector('dialog[open]')).toBeNull();
  });

  it('passes cancellation through and revalidates a cached group snapshot on remount', async () => {
    const first = render(RoomGroupPage);
    await settle();

    expect(mocks.getRoomGroup).toHaveBeenCalledWith(
      'server-a',
      'group-a',
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    );
    expect(first.container.textContent).toContain('Lobby');
    first.unmount();

    const second = render(RoomGroupPage);
    await settle();
    expect(second.container.textContent).toContain('Lobby');
    expect(mocks.getRoomGroup).toHaveBeenCalledTimes(2);
  });

  it('switches query identity when the route group changes', async () => {
    mocks.getRoomGroup.mockImplementation((_serverId: string, groupId: string) =>
      Promise.resolve(managedGroup(groupId === 'group-a' ? 'Lobby' : 'Projects', groupId))
    );
    const { container } = render(RoomGroupPage);
    await settle();

    routeGroupId = 'group-b';
    flushSync();
    await settle();

    expect(container.textContent).toContain('Projects');
    expect((container.querySelector('#room-group-settings-name') as HTMLInputElement).value).toBe(
      'Projects'
    );
  });

  it('preserves a dirty draft while a group projection refreshes the snapshot', async () => {
    mocks.getRoomGroup
      .mockResolvedValueOnce(managedGroup('Lobby'))
      .mockResolvedValueOnce(managedGroup('Remote name'));
    const { container } = render(RoomGroupPage);
    await settle();

    const input = container.querySelector('#room-group-settings-name') as HTMLInputElement;
    input.value = 'Local draft';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    flushSync();

    dispatchGroups(['group-a']);
    await vi.waitFor(() => expect(mocks.getRoomGroup).toHaveBeenCalledTimes(2));
    await settle();

    expect((container.querySelector('#room-group-settings-name') as HTMLInputElement).value).toBe(
      'Local draft'
    );
    expect(container.textContent).toContain('Remote name');
  });

  it('adopts refreshed group fields while the form is pristine', async () => {
    mocks.getRoomGroup
      .mockResolvedValueOnce(managedGroup('Lobby'))
      .mockResolvedValueOnce(managedGroup('Remote name'));
    const { container } = render(RoomGroupPage);
    await settle();

    dispatchGroups(['group-a']);
    await vi.waitFor(() => expect(mocks.getRoomGroup).toHaveBeenCalledTimes(2));
    await settle();

    expect((container.querySelector('#room-group-settings-name') as HTMLInputElement).value).toBe(
      'Remote name'
    );
  });

  it('updates the exact snapshot after a settings mutation', async () => {
    const { container } = render(RoomGroupPage);
    await settle();
    mocks.getRoomGroup.mockResolvedValue(managedGroup('Projects'));

    const input = container.querySelector('#room-group-settings-name') as HTMLInputElement;
    input.value = 'Projects';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    flushSync();
    (container.querySelector('form button[type="submit"]') as HTMLButtonElement).click();

    await vi.waitFor(() => expect(mocks.updateRoomGroup).toHaveBeenCalledOnce());
    await settle();
    expect(mocks.success).toHaveBeenCalledOnce();
    expect(mocks.refreshLayout).not.toHaveBeenCalled();
    expect((container.querySelector('#room-group-settings-name') as HTMLInputElement).value).toBe(
      'Projects'
    );
  });

  it('discards a draft, including one that cannot be saved', async () => {
    const { container } = render(RoomGroupPage);
    await settle();
    const input = container.querySelector('#room-group-settings-name') as HTMLInputElement;
    const original = input.value;
    input.value = ' ';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await settle();
    expect(
      (container.querySelector('form button[type="submit"]') as HTMLButtonElement).disabled
    ).toBe(true);
    [...container.querySelectorAll('button')]
      .find((button) => button.textContent?.trim() === 'Discard changes')!
      .click();
    await settle();
    expect(input.value).toBe(original);
    expect(mocks.updateRoomGroup).not.toHaveBeenCalled();
  });

  it('acknowledges a save without overwriting a newer projected snapshot', async () => {
    const pendingSave = deferred<ReturnType<typeof managedGroup>['group']>();
    mocks.updateRoomGroup.mockReturnValueOnce(pendingSave.promise);
    const { container } = render(RoomGroupPage);
    await settle();

    const input = container.querySelector('#room-group-settings-name') as HTMLInputElement;
    input.value = 'Projects';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    flushSync();
    (container.querySelector('form button[type="submit"]') as HTMLButtonElement).click();
    await vi.waitFor(() => expect(mocks.updateRoomGroup).toHaveBeenCalledOnce());

    mocks.getRoomGroup.mockResolvedValue(managedGroup('Projected name'));
    dispatchGroups(['group-a']);
    await vi.waitFor(() => expect(container.textContent).toContain('Projected name'));

    pendingSave.resolve(managedGroup('Mutation response').group);
    await vi.waitFor(() => expect(mocks.success).toHaveBeenCalledOnce());
    await settle();

    expect(container.textContent).toContain('Projected name');
    expect(container.textContent).not.toContain('Mutation response');
  });

  it('fences a late save response after projected group removal', async () => {
    const pendingSave = deferred<ReturnType<typeof managedGroup>['group']>();
    mocks.updateRoomGroup.mockReturnValueOnce(pendingSave.promise);
    const { container } = render(RoomGroupPage);
    await settle();

    const input = container.querySelector('#room-group-settings-name') as HTMLInputElement;
    input.value = 'Private draft';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    flushSync();
    (container.querySelector('form button[type="submit"]') as HTMLButtonElement).click();
    await vi.waitFor(() => expect(mocks.updateRoomGroup).toHaveBeenCalledOnce());

    mocks.getRoomGroup.mockResolvedValue(null);
    dispatchGroups([]);
    pendingSave.resolve(managedGroup('Private draft').group);
    await settle();

    expect(container.textContent).not.toContain('Private draft');
    expect(mocks.success).not.toHaveBeenCalled();
  });

  it('purges the visible group immediately when projection access disappears', async () => {
    const { container } = render(RoomGroupPage);
    await settle();
    expect(container.textContent).toContain('Lobby');
    mocks.getRoomGroup.mockResolvedValueOnce(null);

    dispatchGroups([]);
    flushSync();

    expect(container.textContent).not.toContain('Lobby');
    expect(container.querySelector('#room-group-settings-name')).toBeNull();
  });
});
