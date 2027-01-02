import { beforeAll } from 'vitest';
import { loadLocaleMessages } from '$lib/i18n/messages';

// Standalone management components do not run the route catalog loader.
beforeAll(() => loadLocaleMessages('en-GB'));

import '../../../app.css';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushSync } from 'svelte';
import { render } from 'vitest-browser-svelte';
import RolePermissionsMatrix from './RolePermissionsMatrix.svelte';
import UserPermissionsMatrix from './UserPermissionsMatrix.svelte';
import { queryClient } from '$lib/query/client';
import { adminQueryKeys } from '$lib/query/admin';
import {
  refreshRegisteredAdminQueries,
  removeRegisteredAdminQueries,
  removeRegisteredAdminUserQueries,
  refreshRegisteredServerQueries
} from '$lib/query/cacheRegistry';

const viewerPermissions = vi.hoisted(() => ({ canAdminManageAccounts: true }));

const permissionMocks = vi.hoisted(() => ({
  getRolePermissionMatrix: vi.fn(),
  getUserPermissionMatrix: vi.fn(),
  setRolePermission: vi.fn(),
  setUserPermission: vi.fn(),
  addMember: vi.fn(),
  removeMember: vi.fn(),
  batchGetRooms: vi.fn(),
  batchGetRoomMembers: vi.fn()
}));

vi.mock('@chatto/client/api/permissions', () => ({
  createPermissionAPI: () => permissionMocks
}));

vi.mock('$lib/state/servers/scope.svelte', () => ({
  useServerScope: () => ({
    serverId: 'origin',
    store: { permissions: viewerPermissions, serverInfo: { supportsPrivateRoomHistory: true } },
    connection: { queryScope: 'permission-loader-test', getAPI: () => permissionMocks },
    isCurrent: () => true
  })
}));

function matrix(subject: { roleName: string } | { userId: string }) {
  return {
    ...subject,
    applicablePermissions: ['message.post', 'room.manage'],
    scopes: [{ id: 'server', label: 'Server', kind: 'SERVER', parentGroupId: '' }],
    cells: [
      {
        permission: 'message.post',
        scopeId: 'server',
        override: 'NONE',
        effective: 'NONE'
      },
      {
        permission: 'room.manage',
        scopeId: 'server',
        override: 'NONE',
        effective: 'NONE'
      }
    ]
  };
}

function cellButton(container: HTMLElement, permission: string): HTMLButtonElement {
  return container.querySelector(`td[data-permission="${permission}"] button`)!;
}

function scopedCellButton(
  container: HTMLElement,
  scopeId: string,
  permission: string
): HTMLButtonElement {
  return container.querySelector(
    `td[data-scope="${scopeId}"][data-permission="${permission}"] button`
  )!;
}

async function settle(): Promise<void> {
  await Promise.resolve();
  await Promise.resolve();
  await Promise.resolve();
  flushSync();
}

beforeEach(() => {
  vi.clearAllMocks();
  viewerPermissions.canAdminManageAccounts = true;
  permissionMocks.batchGetRooms.mockResolvedValue([]);
  permissionMocks.batchGetRoomMembers.mockResolvedValue([]);
  permissionMocks.getRolePermissionMatrix.mockImplementation((roleName: string) =>
    Promise.resolve(matrix({ roleName }))
  );
  permissionMocks.getUserPermissionMatrix.mockImplementation((userId: string) => {
    if (userId === 'bot-a') {
      return Promise.resolve({
        userId,
        applicablePermissions: ['message.post'],
        scopes: [{ id: 'server', label: 'Server', kind: 'SERVER', parentGroupId: '' }],
        cells: [
          {
            permission: 'message.post',
            scopeId: 'server',
            override: 'ALLOW',
            effective: 'DENY',
            allowPermitted: false
          }
        ]
      });
    }
    return Promise.resolve(matrix({ userId }));
  });
  permissionMocks.setRolePermission.mockResolvedValue({});
  permissionMocks.setUserPermission.mockResolvedValue({});
});

afterEach(() => queryClient.clear());

describe('subject permission loaders', () => {
  it('rejects a late user mutation after a permission reset without disposing the matrix', async () => {
    let finishMutation!: (value: { decision: string }) => void;
    permissionMocks.setUserPermission.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finishMutation = resolve;
        })
    );
    const { container } = await render(UserPermissionsMatrix, { props: { userId: 'user-a' } });
    await expect.poll(() => cellButton(container, 'message.post')).toBeTruthy();
    cellButton(container, 'message.post').click();
    await settle();
    const key = adminQueryKeys.userPermissions(
      { serverId: 'origin', connection: { queryScope: 'permission-loader-test' } },
      'user-a'
    );
    await refreshRegisteredServerQueries('origin');
    await expect.poll(() => queryClient.getQueryData(key)).toBeTruthy();
    const fresh = queryClient.getQueryData(key);
    finishMutation({ decision: 'ALLOW' });
    await settle();
    expect(queryClient.getQueryData(key)).toBe(fresh);
    expect(cellButton(container, 'message.post').getAttribute('aria-pressed')).not.toBe('true');
  });

  it('keeps the role filter and cells mounted while permissions refresh', async () => {
    const { container } = await render(RolePermissionsMatrix, { props: { roleName: 'role-a' } });
    await expect.poll(() => cellButton(container, 'message.post')).toBeTruthy();
    const filter = container.querySelector<HTMLInputElement>('[data-testid="permission-filter"]')!;
    filter.value = 'message';
    filter.dispatchEvent(new Event('input', { bubbles: true }));
    flushSync();
    let resolveRefresh!: (value: ReturnType<typeof matrix>) => void;
    permissionMocks.getRolePermissionMatrix.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveRefresh = resolve;
        })
    );
    const refreshing = refreshRegisteredServerQueries('origin');
    await expect.poll(() => resolveRefresh).toBeTruthy();
    expect(container.querySelector('td[data-permission]')).not.toBeNull();
    expect(container.querySelector('[data-testid="permission-filter"]')).toBe(filter);
    expect(filter.value).toBe('message');
    resolveRefresh(matrix({ roleName: 'role-a' }));
    await refreshing;
    await expect.poll(() => cellButton(container, 'message.post')).toBeTruthy();
    expect(container.querySelector('[data-testid="permission-filter"]')).toBe(filter);
    expect(container.querySelector('td[data-permission="room.manage"]')).toBeNull();
  });

  it('preserves the panel, filter and height while an authorization reset clears private cells', async () => {
    const initial = matrix({ userId: 'user-a' });
    initial.scopes[0].label = 'Private scope';
    permissionMocks.getUserPermissionMatrix.mockResolvedValue(initial);
    const { container } = await render(UserPermissionsMatrix, { props: { userId: 'user-a' } });
    await expect.poll(() => container.querySelector('td[data-permission]')).toBeTruthy();
    const panel = container.querySelector<HTMLElement>(
      '[data-testid="subject-permissions-matrix"]'
    )!;
    const filter = container.querySelector<HTMLInputElement>('[data-testid="permission-filter"]')!;
    filter.value = 'message';
    filter.dispatchEvent(new Event('input', { bubbles: true }));
    flushSync();
    await vi.waitFor(() =>
      expect(container.querySelector('td[data-permission="room.manage"]')).toBeNull()
    );
    // ResizeObserver delivers the measurement at the next rendering step.
    await new Promise<void>((resolve) =>
      requestAnimationFrame(() => requestAnimationFrame(() => resolve()))
    );
    const height = panel.getBoundingClientRect().height;
    expect(height).toBeGreaterThan(0);
    let resolveRefresh!: (value: ReturnType<typeof matrix>) => void;
    permissionMocks.getUserPermissionMatrix.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveRefresh = resolve;
        })
    );

    removeRegisteredAdminQueries('origin');
    await expect.poll(() => panel.getAttribute('aria-busy')).toBe('true');
    expect(container.querySelector('td[data-permission]')).toBeNull();
    expect(container.textContent).not.toContain('Private scope');
    expect(container.querySelector('[data-testid="permission-filter"]')).toBe(filter);
    expect(filter.value).toBe('message');
    expect(panel.getBoundingClientRect().height).toBeGreaterThanOrEqual(height);

    resolveRefresh(matrix({ userId: 'user-a' }));
    await expect.poll(() => panel.getAttribute('aria-busy')).toBe('false');
    expect(container.querySelector('[data-testid="subject-permissions-matrix"]')).toBe(panel);
    expect(container.querySelector('[data-testid="permission-filter"]')).toBe(filter);
    expect(filter.value).toBe('message');
    expect(container.querySelector('td[data-permission="message.post"]')).not.toBeNull();
  });

  it('keeps the same matrix elements mounted while refreshed data replaces their cells', async () => {
    let resolveRefresh: ((value: ReturnType<typeof matrix>) => void) | undefined;
    const rendered = await render(RolePermissionsMatrix, { props: { roleName: 'role-a' } });
    await settle();
    await vi.waitFor(() => expect(rendered.container.querySelector('table')).not.toBeNull());
    const originalTable = rendered.container.querySelector('table');
    const originalCell = rendered.container.querySelector(
      'td[data-scope="server"][data-permission="message.post"]'
    );
    permissionMocks.getRolePermissionMatrix.mockImplementationOnce(
      () => new Promise((resolve) => (resolveRefresh = resolve))
    );

    refreshRegisteredAdminQueries('origin');
    await settle();

    expect(rendered.container.querySelector('table')).toBe(originalTable);
    expect(
      rendered.container.querySelector('td[data-scope="server"][data-permission="message.post"]')
    ).toBe(originalCell);

    const refreshed = matrix({ roleName: 'role-a' });
    refreshed.cells[0].override = 'ALLOW';
    resolveRefresh?.(refreshed);
    await vi.waitFor(() => {
      expect(cellButton(rendered.container, 'message.post').getAttribute('aria-label')).toContain(
        'Override allow'
      );
    });
    expect(rendered.container.querySelector('table')).toBe(originalTable);
    expect(
      rendered.container.querySelector('td[data-scope="server"][data-permission="message.post"]')
    ).toBe(originalCell);
  });

  it('isolates pending role mutation state after route reuse', async () => {
    const mutations: Array<{
      resolve: (value: object) => void;
      reject: (error: Error) => void;
    }> = [];
    permissionMocks.setRolePermission.mockImplementation(
      () =>
        new Promise<object>((resolve, reject) => {
          mutations.push({ resolve, reject });
        })
    );
    const rendered = await render(RolePermissionsMatrix, { props: { roleName: 'role-a' } });
    await settle();
    await vi.waitFor(() => expect(rendered.container.querySelector('table')).not.toBeNull());

    cellButton(rendered.container, 'message.post').click();
    await rendered.rerender({ roleName: 'role-b' });
    await settle();

    const replacementButton = cellButton(rendered.container, 'message.post');
    expect(replacementButton.disabled).toBe(false);
    replacementButton.click();
    await settle();
    expect(cellButton(rendered.container, 'message.post').disabled).toBe(true);

    mutations[0].reject(new Error('stale role failure'));
    await settle();

    expect(permissionMocks.getRolePermissionMatrix).toHaveBeenCalledWith(
      'role-b',
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    );
    expect(rendered.container.textContent).not.toContain('stale role failure');
    expect(cellButton(rendered.container, 'message.post').disabled).toBe(true);

    mutations[1].resolve({});
    await vi.waitFor(() =>
      expect(cellButton(rendered.container, 'message.post').disabled).toBe(false)
    );
  });

  it('isolates pending user mutation state after route reuse', async () => {
    const mutations: Array<{
      resolve: (value: object) => void;
      reject: (error: Error) => void;
    }> = [];
    permissionMocks.setUserPermission.mockImplementation(
      () =>
        new Promise<object>((resolve, reject) => {
          mutations.push({ resolve, reject });
        })
    );
    const rendered = await render(UserPermissionsMatrix, { props: { userId: 'user-a' } });
    await settle();
    await vi.waitFor(() => expect(rendered.container.querySelector('table')).not.toBeNull());

    cellButton(rendered.container, 'message.post').click();
    await rendered.rerender({ userId: 'user-b' });
    await settle();

    const replacementButton = cellButton(rendered.container, 'message.post');
    expect(replacementButton.disabled).toBe(false);
    replacementButton.click();
    await settle();
    expect(cellButton(rendered.container, 'message.post').disabled).toBe(true);

    mutations[0].reject(new Error('stale user failure'));
    await settle();

    expect(permissionMocks.getUserPermissionMatrix).toHaveBeenCalledWith(
      'user-b',
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    );
    expect(rendered.container.textContent).not.toContain('stale user failure');
    expect(cellButton(rendered.container, 'message.post').disabled).toBe(true);

    mutations[1].resolve({});
    await vi.waitFor(() =>
      expect(cellButton(rendered.container, 'message.post').disabled).toBe(false)
    );
  });

  it('scrubs a mounted user matrix without refetching after realtime user removal', async () => {
    const rendered = await render(UserPermissionsMatrix, { props: { userId: 'user-a' } });
    await settle();
    await vi.waitFor(() => expect(rendered.container.querySelector('table')).not.toBeNull());
    expect(rendered.container.querySelector('table')).not.toBeNull();

    removeRegisteredAdminUserQueries('origin', 'user-a');
    await settle();

    expect(rendered.container.querySelector('table')).toBeNull();
    expect(permissionMocks.getUserPermissionMatrix).toHaveBeenCalledOnce();
  });

  it('updates a user permission without remounting the matrix or changing page scroll', async () => {
    let resolveMutation: ((value: object) => void) | undefined;
    permissionMocks.setUserPermission.mockImplementation(
      () => new Promise<object>((resolve) => (resolveMutation = resolve))
    );
    const rendered = await render(UserPermissionsMatrix, { props: { userId: 'user-a' } });
    await settle();
    await vi.waitFor(() => expect(rendered.container.querySelector('table')).not.toBeNull());
    rendered.container.style.height = '80px';
    rendered.container.style.overflowY = 'auto';
    rendered.container.scrollTop = 60;
    const originalScrollTop = rendered.container.scrollTop;
    const originalTable = rendered.container.querySelector('table');

    cellButton(rendered.container, 'message.post').click();
    await settle();
    resolveMutation?.({ decision: 'ALLOW' });

    await vi.waitFor(() =>
      expect(cellButton(rendered.container, 'message.post').disabled).toBe(false)
    );
    expect(rendered.container.querySelector('table')).toBe(originalTable);
    expect(rendered.container.scrollTop).toBe(originalScrollTop);
  });

  it('updates only the active cell in a binary user matrix', async () => {
    let resolveMutation: ((value: object) => void) | undefined;
    permissionMocks.setUserPermission.mockImplementation(
      () => new Promise<object>((resolve) => (resolveMutation = resolve))
    );
    const rendered = await render(UserPermissionsMatrix, {
      props: { userId: 'user-a', decisionMode: 'binary' }
    });
    await settle();
    await vi.waitFor(() => expect(rendered.container.querySelector('table')).not.toBeNull());
    const originalTable = rendered.container.querySelector('table');
    const originalTarget = cellButton(rendered.container, 'message.post');
    const originalOther = cellButton(rendered.container, 'room.manage');
    const otherClassName = originalOther.className;

    originalTarget.click();
    await settle();

    expect(cellButton(rendered.container, 'message.post')).toBe(originalTarget);
    expect(originalTarget.disabled).toBe(false);
    expect(originalTarget.getAttribute('aria-disabled')).toBe('true');
    expect(cellButton(rendered.container, 'room.manage')).toBe(originalOther);
    expect(originalOther.disabled).toBe(false);
    expect(originalOther.className).toBe(otherClassName);
    originalOther.click();
    expect(permissionMocks.setUserPermission).toHaveBeenCalledOnce();

    resolveMutation?.({ decision: 'ALLOW' });
    await vi.waitFor(() => expect(originalTarget.getAttribute('aria-disabled')).toBeNull());

    expect(rendered.container.querySelector('table')).toBe(originalTable);
    expect(cellButton(rendered.container, 'room.manage')).toBe(originalOther);
    expect(permissionMocks.getUserPermissionMatrix).toHaveBeenCalledOnce();
    expect(
      queryClient.getQueryState(
        adminQueryKeys.userPermissions(
          { serverId: 'origin', connection: { queryScope: 'permission-loader-test' } },
          'user-a'
        )
      )?.isInvalidated
    ).toBe(true);
  });

  it('keeps a ceiling-blocked inherited room inert without writing a denial', async () => {
    permissionMocks.getUserPermissionMatrix.mockResolvedValue({
      userId: 'bot-inheritance',
      applicablePermissions: ['message.post'],
      scopes: [
        { id: 'server', label: 'Server', kind: 'SERVER', parentGroupId: '' },
        { id: 'group:general', label: 'General', kind: 'GROUP', parentGroupId: '' },
        { id: 'room:lobby', label: 'Lobby', kind: 'ROOM', parentGroupId: 'general' }
      ],
      cells: [
        {
          permission: 'message.post',
          scopeId: 'server',
          override: 'NONE',
          effective: 'NONE'
        },
        {
          permission: 'message.post',
          scopeId: 'group:general',
          override: 'ALLOW',
          effective: 'ALLOW'
        },
        {
          permission: 'message.post',
          scopeId: 'room:lobby',
          override: 'NONE',
          effective: 'ALLOW',
          allowPermitted: false
        }
      ]
    });
    const rendered = await render(UserPermissionsMatrix, {
      props: { userId: 'bot-inheritance', decisionMode: 'binary', ownerCapped: true }
    });
    await expect
      .poll(() => scopedCellButton(rendered.container, 'group:general', 'message.post'))
      .toBeTruthy();
    const table = rendered.container.querySelector('table');
    const group = scopedCellButton(rendered.container, 'group:general', 'message.post');
    const room = scopedCellButton(rendered.container, 'room:lobby', 'message.post');
    const groupClassName = group.className;

    expect(room.title).toContain('Enabled · Inherited from a broader scope');
    expect(room.querySelector('[class~="bg-warning/20"]')).not.toBeNull();
    expect(room.querySelector('[class~="icon-[uil--lock]"]')).not.toBeNull();
    expect(room.disabled).toBe(true);

    room.click();
    await settle();
    await vi.waitFor(() => expect(rendered.container.querySelector('table')).not.toBeNull());

    expect(permissionMocks.setUserPermission).not.toHaveBeenCalled();
    expect(rendered.container.querySelector('table')).toBe(table);
    expect(scopedCellButton(rendered.container, 'group:general', 'message.post')).toBe(group);
    expect(group.className).toBe(groupClassName);
    expect(room.querySelector('[class~="bg-warning/20"]')).not.toBeNull();
    expect(room.querySelector('[class~="icon-[uil--lock]"]')).not.toBeNull();
    expect(room.disabled).toBe(true);
    expect(rendered.container.querySelector('table')).toBe(table);
    expect(permissionMocks.getUserPermissionMatrix).toHaveBeenCalledOnce();
  });

  it('shows a bot narrow permission as enabled when message.read includes it', async () => {
    permissionMocks.getUserPermissionMatrix.mockResolvedValue({
      userId: 'bot-read',
      applicablePermissions: ['message.read', 'message.read-interactions'],
      scopes: [{ id: 'server', label: 'Server', kind: 'SERVER', parentGroupId: '' }],
      cells: [
        {
          permission: 'message.read',
          scopeId: 'server',
          override: 'ALLOW',
          effective: 'ALLOW',
          allowPermitted: true
        },
        {
          permission: 'message.read-interactions',
          scopeId: 'server',
          override: 'NONE',
          effective: 'ALLOW',
          allowPermitted: true
        }
      ]
    });
    const rendered = await render(UserPermissionsMatrix, {
      props: { userId: 'bot-read', decisionMode: 'binary', ownerCapped: true }
    });
    await settle();
    await vi.waitFor(() => expect(rendered.container.querySelector('table')).not.toBeNull());

    const child = scopedCellButton(rendered.container, 'server', 'message.read-interactions');
    expect(child.title).toContain('Included by message.read');
    expect(child.querySelector('[class~="icon-[uil--lock]"]')).not.toBeNull();
    expect(child.disabled).toBe(true);
  });

  it('serializes role mutations within one resource', async () => {
    let resolveMutation: ((value: object) => void) | undefined;
    permissionMocks.setRolePermission.mockImplementation(
      () => new Promise<object>((resolve) => (resolveMutation = resolve))
    );
    const rendered = await render(RolePermissionsMatrix, { props: { roleName: 'role-a' } });
    await settle();
    await vi.waitFor(() => expect(rendered.container.querySelector('table')).not.toBeNull());

    cellButton(rendered.container, 'message.post').click();
    await settle();
    expect(cellButton(rendered.container, 'room.manage').disabled).toBe(true);

    cellButton(rendered.container, 'room.manage').click();
    cellButton(rendered.container, 'message.post').click();
    expect(permissionMocks.setRolePermission).toHaveBeenCalledOnce();

    resolveMutation?.({});
    await vi.waitFor(() => {
      expect(cellButton(rendered.container, 'message.post').disabled).toBe(false);
      expect(cellButton(rendered.container, 'room.manage').disabled).toBe(false);
    });
  });

  it('invalidates cached user matrices after a role permission changes', async () => {
    const connection = { queryScope: 'permission-loader-test' };
    const userPermissionKey = adminQueryKeys.userPermissions(
      { serverId: 'origin', connection },
      'user-a'
    );
    queryClient.setQueryData(userPermissionKey, matrix({ userId: 'user-a' }));
    const rendered = await render(RolePermissionsMatrix, { props: { roleName: 'role-a' } });
    await settle();
    await vi.waitFor(() => expect(rendered.container.querySelector('table')).not.toBeNull());

    cellButton(rendered.container, 'message.post').click();

    await vi.waitFor(() =>
      expect(queryClient.getQueryState(userPermissionKey)?.isInvalidated).toBe(true)
    );
  });

  it('serializes user mutations within one resource', async () => {
    let resolveMutation: ((value: object) => void) | undefined;
    permissionMocks.setUserPermission.mockImplementation(
      () => new Promise<object>((resolve) => (resolveMutation = resolve))
    );
    const rendered = await render(UserPermissionsMatrix, { props: { userId: 'user-a' } });
    await settle();
    await vi.waitFor(() => expect(rendered.container.querySelector('table')).not.toBeNull());

    cellButton(rendered.container, 'message.post').click();
    await settle();
    expect(cellButton(rendered.container, 'room.manage').disabled).toBe(true);

    cellButton(rendered.container, 'room.manage').click();
    cellButton(rendered.container, 'message.post').click();
    expect(permissionMocks.setUserPermission).toHaveBeenCalledOnce();

    resolveMutation?.({});
    await vi.waitFor(() => {
      expect(cellButton(rendered.container, 'message.post').disabled).toBe(false);
      expect(cellButton(rendered.container, 'room.manage').disabled).toBe(false);
    });
  });

  it('shows the owner ceiling and writes bot decisions through the user permission API', async () => {
    const rendered = await render(UserPermissionsMatrix, {
      props: { userId: 'bot-a', subjectKind: 'bot', ownerCapped: true }
    });
    await settle();
    await vi.waitFor(() => expect(rendered.container.querySelector('table')).not.toBeNull());

    const button = cellButton(rendered.container, 'message.post');
    expect(button.querySelector('[class~="icon-[uil--exclamation-triangle]"]')).not.toBeNull();
    expect(button.querySelector('[class~="icon-[uil--lock]"]')).toBeNull();
    expect(rendered.container.textContent).toContain('your bot');

    button.click();
    await settle();
    expect(permissionMocks.setUserPermission).toHaveBeenCalledWith({
      userId: 'bot-a',
      permission: 'message.post',
      scope: { tier: 'server' },
      state: 'deny'
    });
  });
});

describe('account membership mutations', () => {
  async function confirmMembership() {
    await expect.poll(() => document.querySelector('dialog[open]')).toBeTruthy();
    expect(document.querySelector('dialog[open]')?.textContent).toContain(
      'Confirm to apply this membership change immediately.'
    );
    document.querySelector<HTMLButtonElement>('dialog[open] button[type="submit"]')!.click();
    await settle();
  }

  beforeEach(() => {
    permissionMocks.batchGetRooms.mockResolvedValue([
      { id: 'work', isUniversal: false, archived: false, canManageRoom: false }
    ]);
  });
  function botMatrix() {
    return {
      ...matrix({ userId: 'membership-bot' }),
      scopes: [
        {
          id: 'room:work',
          label: 'work',
          kind: 'ROOM',
          parentGroupId: ''
        }
      ],
      cells: [
        { permission: 'room.manage', scopeId: 'room:work', override: 'NONE', effective: 'NONE' }
      ]
    };
  }

  it('refreshes bot permission and join controls in place across management changes', async () => {
    viewerPermissions.canAdminManageAccounts = false;
    const snapshot = () => ({
      ...botMatrix(),
      cells: [
        {
          permission: 'room.manage',
          scopeId: 'room:work',
          override: 'NONE',
          effective: 'NONE',
          // The owner's entitlement ceiling does not follow session activation.
          allowPermitted: true
        }
      ]
    });
    permissionMocks.getUserPermissionMatrix.mockImplementation(async () => snapshot());
    const { container } = await render(UserPermissionsMatrix, {
      props: { userId: 'membership-bot', ownerCapped: true, decisionMode: 'binary' }
    });
    const join = () =>
      container.querySelector<HTMLButtonElement>('button[aria-label="Add account to #work"]');
    await expect.poll(() => join()?.disabled).toBe(true);
    const table = container.querySelector('table');

    for (const active of [true, false, true]) {
      viewerPermissions.canAdminManageAccounts = active;
      refreshRegisteredAdminQueries('origin');
      await expect.poll(() => join()?.disabled).toBe(!active);
      await expect
        .poll(() => scopedCellButton(container, 'room:work', 'room.manage').disabled)
        .toBe(false);
      expect(container.querySelector('table')).toBe(table);
    }
  });

  it('discards an older first load when management permissions change', async () => {
    viewerPermissions.canAdminManageAccounts = true;
    let resolveOld!: (value: ReturnType<typeof botMatrix>) => void;
    let oldSignal!: AbortSignal;
    permissionMocks.getUserPermissionMatrix
      .mockImplementationOnce((_userId, { signal }) => {
        oldSignal = signal;
        return new Promise((resolve) => {
          resolveOld = resolve;
        });
      })
      .mockResolvedValue(botMatrix());
    const { container } = await render(UserPermissionsMatrix, {
      props: { userId: 'membership-bot', ownerCapped: true, decisionMode: 'binary' }
    });
    await expect.poll(() => permissionMocks.getUserPermissionMatrix.mock.calls.length).toBe(1);
    viewerPermissions.canAdminManageAccounts = false;
    refreshRegisteredAdminQueries('origin');
    const join = () =>
      container.querySelector<HTMLButtonElement>('button[aria-label="Add account to #work"]');
    await expect.poll(() => join()?.disabled).toBe(true);
    expect(oldSignal.aborted).toBe(true);
    resolveOld(botMatrix());
    await settle();
    expect(join()?.disabled).toBe(true);
    expect(permissionMocks.addMember).not.toHaveBeenCalled();
  });

  it('confirms membership before saving immediately without writing permissions', async () => {
    permissionMocks.getUserPermissionMatrix.mockResolvedValue(botMatrix());
    permissionMocks.addMember.mockImplementation(async () => {
      permissionMocks.batchGetRoomMembers.mockResolvedValue([{ id: 'membership-bot' }]);
      return {};
    });
    permissionMocks.removeMember.mockImplementation(async () => {
      permissionMocks.batchGetRoomMembers.mockResolvedValue([]);
      return true;
    });
    const { container } = await render(UserPermissionsMatrix, {
      props: { userId: 'membership-bot', ownerCapped: false, decisionMode: 'tri-state' }
    });
    await expect
      .poll(() => container.querySelector('button[aria-label="Add account to #work"]'))
      .toBeTruthy();
    (
      container.querySelector('button[aria-label="Add account to #work"]') as HTMLButtonElement
    ).click();
    expect(permissionMocks.addMember).not.toHaveBeenCalled();
    await confirmMembership();
    await expect.poll(() => permissionMocks.addMember.mock.calls.length).toBe(1);
    expect(permissionMocks.addMember).toHaveBeenCalledWith({
      roomId: 'work',
      userId: 'membership-bot'
    });
    await expect
      .poll(
        () =>
          container.querySelector<HTMLButtonElement>(
            'button[aria-label="Remove account from #work"]'
          )?.disabled
      )
      .toBe(false);
    (
      container.querySelector('button[aria-label="Remove account from #work"]') as HTMLButtonElement
    ).click();
    expect(permissionMocks.removeMember).not.toHaveBeenCalled();
    await confirmMembership();
    await expect.poll(() => permissionMocks.removeMember.mock.calls.length).toBe(1);
    await expect
      .poll(() => container.querySelector('button[aria-label="Add account to #work"]'))
      .toBeTruthy();
    expect(permissionMocks.setUserPermission).not.toHaveBeenCalled();
  });

  it('omits the channel prefix in the conversation cell and confirmation', async () => {
    permissionMocks.batchGetRooms.mockResolvedValue([
      { id: 'work', isConversation: true, isPrivate: true, canManageRoom: true }
    ]);
    permissionMocks.getUserPermissionMatrix.mockResolvedValue({ ...botMatrix(), userId: 'human' });
    const { container } = await render(UserPermissionsMatrix, { props: { userId: 'human' } });
    const button = () =>
      container.querySelector<HTMLButtonElement>('button[aria-label="Add account to work"]');
    await expect.poll(() => button()?.disabled).toBe(false);
    button()!.click();
    await expect
      .poll(() => document.querySelector('dialog[open]')?.textContent)
      .toContain('Add account to work');
  });

  it('lets a scoped room manager add a human without room.join', async () => {
    viewerPermissions.canAdminManageAccounts = false;
    permissionMocks.batchGetRooms.mockResolvedValue([
      { id: 'work', isUniversal: false, archived: false, canManageRoom: true }
    ]);
    permissionMocks.getUserPermissionMatrix.mockResolvedValue({ ...botMatrix(), userId: 'human' });
    permissionMocks.addMember.mockResolvedValue({});
    const { container } = await render(UserPermissionsMatrix, { props: { userId: 'human' } });
    await expect
      .poll(
        () =>
          container.querySelector<HTMLButtonElement>('button[aria-label="Add account to #work"]')
            ?.disabled
      )
      .toBe(false);
    container
      .querySelector<HTMLButtonElement>('button[aria-label="Add account to #work"]')!
      .click();
    expect(permissionMocks.addMember).not.toHaveBeenCalled();
    await confirmMembership();
    await expect.poll(() => permissionMocks.addMember.mock.calls.length).toBe(1);
    expect(permissionMocks.addMember).toHaveBeenCalledWith({ roomId: 'work', userId: 'human' });
    expect(permissionMocks.setUserPermission).not.toHaveBeenCalled();
  });

  it.each([false, true])(
    'cancels a membership change without writing, joined=%s',
    async (joined) => {
      permissionMocks.getUserPermissionMatrix.mockResolvedValue(botMatrix());
      permissionMocks.batchGetRoomMembers.mockResolvedValue(
        joined ? [{ id: 'membership-bot' }] : []
      );
      const { container } = await render(UserPermissionsMatrix, {
        props: { userId: 'membership-bot' }
      });
      const label = joined ? 'Remove account from #work' : 'Add account to #work';
      await expect
        .poll(() => container.querySelector(`button[aria-label="${label}"]`))
        .toBeTruthy();
      container.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`)!.click();
      await expect.poll(() => document.querySelector('dialog[open]')).toBeTruthy();
      const cancel = [...document.querySelectorAll<HTMLButtonElement>('dialog[open] button')].find(
        (button) => button.textContent?.trim() === 'Cancel'
      );
      cancel!.click();
      await expect.poll(() => document.querySelector('dialog[open]')).toBeNull();
      expect(permissionMocks.addMember).not.toHaveBeenCalled();
      expect(permissionMocks.removeMember).not.toHaveBeenCalled();
      expect(permissionMocks.setUserPermission).not.toHaveBeenCalled();
    }
  );

  it('discards an unconfirmed action when the account changes', async () => {
    permissionMocks.getUserPermissionMatrix.mockImplementation((userId: string) =>
      Promise.resolve({ ...botMatrix(), userId })
    );
    const rendered = await render(UserPermissionsMatrix, { props: { userId: 'membership-bot' } });
    await expect
      .poll(() => rendered.container.querySelector('button[aria-label="Add account to #work"]'))
      .toBeTruthy();
    rendered.container
      .querySelector<HTMLButtonElement>('button[aria-label="Add account to #work"]')!
      .click();
    await expect.poll(() => document.querySelector('dialog[open]')).toBeTruthy();
    await rendered.rerender({ userId: 'other-account' });
    await expect.poll(() => document.querySelector('dialog[open]')).toBeNull();
    await rendered.rerender({ userId: 'membership-bot' });
    await settle();
    await vi.waitFor(() => expect(rendered.container.querySelector('table')).not.toBeNull());
    expect(document.querySelector('dialog[open]')).toBeNull();
    expect(permissionMocks.addMember).not.toHaveBeenCalled();
  });

  it('rechecks membership availability when confirming', async () => {
    permissionMocks.getUserPermissionMatrix.mockResolvedValue(botMatrix());
    const { container } = await render(UserPermissionsMatrix, {
      props: { userId: 'membership-bot' }
    });
    await expect
      .poll(() => container.querySelector('button[aria-label="Add account to #work"]'))
      .toBeTruthy();
    container
      .querySelector<HTMLButtonElement>('button[aria-label="Add account to #work"]')!
      .click();
    await expect.poll(() => document.querySelector('dialog[open]')).toBeTruthy();
    permissionMocks.batchGetRooms.mockResolvedValue([
      { id: 'work', isUniversal: false, archived: true, canManageRoom: false }
    ]);
    refreshRegisteredAdminQueries('origin');
    const key = adminQueryKeys.userPermissions(
      { serverId: 'origin', connection: { queryScope: 'permission-loader-test' } },
      'membership-bot'
    );
    await expect
      .poll(
        () =>
          queryClient.getQueryData<{
            scopes: { membership?: { canJoin: boolean } }[];
          }>(key)?.scopes[0]?.membership?.canJoin
      )
      .toBe(false);
    await confirmMembership();
    expect(permissionMocks.addMember).not.toHaveBeenCalled();
  });

  it.each([false, true])(
    'lets the owner add a bot without a bot join grant, owner joined=%s',
    async (isMember) => {
      viewerPermissions.canAdminManageAccounts = false;
      permissionMocks.batchGetRooms.mockResolvedValue([
        {
          id: 'work',
          isUniversal: false,
          archived: false,
          canManageRoom: false,
          canJoinRoom: !isMember,
          canRejoin: true,
          isMember
        }
      ]);
      permissionMocks.getUserPermissionMatrix.mockResolvedValue(botMatrix());
      const { container } = await render(UserPermissionsMatrix, {
        props: { userId: 'membership-bot', ownerCapped: true, decisionMode: 'binary' }
      });
      const join = () =>
        container.querySelector<HTMLButtonElement>('button[aria-label="Add account to #work"]');
      await expect.poll(() => join()?.disabled).toBe(false);
      join()!.click();
      await confirmMembership();
      expect(permissionMocks.addMember).toHaveBeenCalledWith({
        roomId: 'work',
        userId: 'membership-bot'
      });
      expect(permissionMocks.setUserPermission).not.toHaveBeenCalled();
    }
  );

  it('keeps a bot join locked when the actor cannot join despite the bot grant', async () => {
    viewerPermissions.canAdminManageAccounts = false;
    permissionMocks.batchGetRooms.mockResolvedValue([
      { id: 'work', isUniversal: false, archived: false, canManageRoom: false, canJoinRoom: false }
    ]);
    permissionMocks.getUserPermissionMatrix.mockResolvedValue({
      ...botMatrix(),
      cells: [
        ...botMatrix().cells,
        { permission: 'room.join', scopeId: 'room:work', override: 'ALLOW', effective: 'ALLOW' }
      ]
    });
    const { container } = await render(UserPermissionsMatrix, {
      props: { userId: 'membership-bot', ownerCapped: true }
    });
    await expect
      .poll(
        () =>
          container.querySelector<HTMLButtonElement>('button[aria-label="Add account to #work"]')
            ?.disabled
      )
      .toBe(true);
    expect(permissionMocks.addMember).not.toHaveBeenCalled();
  });

  it('retains authoritative membership after a failed join and allows retry', async () => {
    permissionMocks.getUserPermissionMatrix.mockResolvedValue(botMatrix());
    permissionMocks.addMember.mockRejectedValue(new Error('denied'));
    const { container } = await render(UserPermissionsMatrix, {
      props: { userId: 'membership-bot', ownerCapped: true, decisionMode: 'binary' }
    });
    await expect
      .poll(() => container.querySelector('button[aria-label="Add account to #work"]'))
      .toBeTruthy();
    (
      container.querySelector('button[aria-label="Add account to #work"]') as HTMLButtonElement
    ).click();
    await confirmMembership();
    await expect.poll(() => container.textContent).toContain('Failed to join room');
    await expect
      .poll(
        () =>
          container.querySelector<HTMLButtonElement>('button[aria-label="Add account to #work"]')
            ?.disabled
      )
      .toBe(false);
    expect(permissionMocks.getUserPermissionMatrix.mock.calls.length).toBeGreaterThan(1);
    expect(permissionMocks.setUserPermission).not.toHaveBeenCalled();
  });
  it('ignores a late membership failure after switching bots', async () => {
    let rejectJoin: ((error: Error) => void) | undefined;
    permissionMocks.getUserPermissionMatrix.mockImplementation((userId: string) =>
      Promise.resolve({ ...botMatrix(), userId })
    );
    permissionMocks.addMember.mockImplementation(
      () =>
        new Promise((_resolve, reject) => {
          rejectJoin = reject;
        })
    );
    const rendered = await render(UserPermissionsMatrix, {
      props: { userId: 'membership-bot', ownerCapped: true, decisionMode: 'binary' }
    });
    await expect
      .poll(() => rendered.container.querySelector('button[aria-label="Add account to #work"]'))
      .toBeTruthy();
    (
      rendered.container.querySelector(
        'button[aria-label="Add account to #work"]'
      ) as HTMLButtonElement
    ).click();
    await confirmMembership();
    await expect.poll(() => rejectJoin).toBeTruthy();
    await rendered.rerender({ userId: 'replacement-bot' });
    await expect
      .poll(() =>
        permissionMocks.getUserPermissionMatrix.mock.calls.some(([id]) => id === 'replacement-bot')
      )
      .toBe(true);
    rejectJoin!(new Error('stale failure'));
    await settle();
    await vi.waitFor(() => expect(rendered.container.querySelector('table')).not.toBeNull());
    expect(rendered.container.textContent).not.toContain('Failed to join room');
    expect(
      rendered.container.querySelector<HTMLButtonElement>(
        'button[aria-label="Add account to #work"]'
      )?.disabled
    ).toBe(false);
  });
});

it.each(['role', 'user'] as const)(
  'discards a delayed matrix after %s navigation',
  async (kind) => {
    const read =
      kind === 'role'
        ? permissionMocks.getRolePermissionMatrix
        : permissionMocks.getUserPermissionMatrix;
    const subject = (id: string) => (kind === 'role' ? { roleName: id } : { userId: id });
    let resolveNext!: (value: ReturnType<typeof matrix>) => void;
    read.mockImplementation((id: string) => {
      if (id === 'first')
        return new Promise((resolve) => {
          resolveNext = resolve;
        });
      return Promise.resolve(matrix(subject(id)));
    });
    const rendered =
      kind === 'role'
        ? await render(RolePermissionsMatrix, { props: { roleName: 'first' } })
        : await render(UserPermissionsMatrix, { props: { userId: 'first' } });
    await vi.waitFor(() => expect(resolveNext).toBeTypeOf('function'));
    expect(rendered.container.querySelector('[data-scope="server"]')).toBeNull();
    const signal = read.mock.calls.find(([id]) => id === 'first')?.[1].signal as AbortSignal;
    await rendered.rerender(kind === 'role' ? { roleName: 'second' } : { userId: 'second' });
    await vi.waitFor(() => expect(signal.aborted).toBe(true));
    const late = matrix(subject('first'));
    late.scopes = [{ id: 'room:late', label: 'Late scope', kind: 'ROOM', parentGroupId: '' }];
    resolveNext(late);
    await settle();
    await vi.waitFor(() => expect(rendered.container.querySelector('table')).not.toBeNull());
    expect(rendered.container.querySelector('[data-scope="room:late"]')).toBeNull();
  }
);

it.each(['role', 'user'] as const)(
  'loads every %s column in one request without scrolling',
  async (kind) => {
    const read =
      kind === 'role'
        ? permissionMocks.getRolePermissionMatrix
        : permissionMocks.getUserPermissionMatrix;
    read.mockImplementation((id: string) => {
      const result = matrix(kind === 'role' ? { roleName: id } : { userId: id });
      result.scopes = Array.from({ length: 205 }, (_, index) => ({
        id: `room:${index}`,
        label: `Room ${index}`,
        kind: 'ROOM',
        parentGroupId: ''
      }));
      result.cells = result.scopes.map((scope) => ({
        permission: 'message.post',
        scopeId: scope.id,
        override: 'NONE',
        effective: 'NONE'
      }));
      return Promise.resolve(result);
    });
    const host = document.createElement('div');
    host.style.width = '319.5px';
    document.body.append(host);
    try {
      const rendered =
        kind === 'role'
          ? await render(RolePermissionsMatrix, { target: host, props: { roleName: 'large' } })
          : await render(UserPermissionsMatrix, {
              target: host,
              props: { userId: 'large', fillHeight: true }
            });
      await expect
        .poll(() => rendered.container.querySelectorAll('thead th[data-scope]').length)
        .toBe(205);
      expect(read).toHaveBeenCalledWith('large', { signal: expect.any(AbortSignal) });
      const outer = rendered.container.querySelector<HTMLElement>('.data-table-viewport')!;
      const scroller = outer.querySelector<HTMLElement>('[role="region"]') ?? outer;
      expect(scroller.scrollLeft).toBe(0);
      scroller.scrollLeft = scroller.scrollWidth;
      const last = rendered.container.querySelector('th[data-scope="room:204"]')!;
      expect(last.getBoundingClientRect().left).toBeLessThan(
        scroller.getBoundingClientRect().right
      );
      expect(last.getBoundingClientRect().right).toBeLessThanOrEqual(
        scroller.getBoundingClientRect().right + 1
      );
      expect(read).toHaveBeenCalledOnce();
    } finally {
      host.remove();
    }
  }
);
