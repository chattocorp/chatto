import { beforeAll } from 'vitest';
import { loadLocaleMessages } from '$lib/i18n/messages';

// Standalone management components do not run the route catalog loader.
beforeAll(() => loadLocaleMessages('en-GB'));

import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushSync } from 'svelte';
import { Code, ConnectError } from '@connectrpc/connect';
import { render } from 'vitest-browser-svelte';
import type { RoleDetails, RoleMemberPage, ServerRole } from '@chatto/client/api/roles';
import { adminQueryKeys } from '$lib/query/admin';
import { queryClient } from '$lib/query/client';
import { createTestServerScope, type TestServerScope } from '$lib/test-utils/serverScope.svelte';

const { mocks } = vi.hoisted(() => ({
  mocks: {
    getRole: vi.fn(),
    listMembers: vi.fn(),
    updateRole: vi.fn(),
    deleteRole: vi.fn(),
    goto: vi.fn(),
    beforeNavigate: vi.fn()
  }
}));

vi.mock('$app/state', () => ({
  page: {
    params: {
      get name() {
        return activeRoleName;
      }
    }
  }
}));

vi.mock('$app/navigation', () => ({ goto: mocks.goto, beforeNavigate: mocks.beforeNavigate }));
vi.mock('$app/paths', () => ({
  base: '',
  resolve: (path: string, params?: Record<string, string>) =>
    Object.entries(params ?? {}).reduce(
      (resolved, [key, value]) => resolved.replace(`[${key}]`, value),
      path
    )
}));
vi.mock('$lib/navigation', () => ({ serverIdToSegment: (serverId: string) => serverId }));
vi.mock(
  '$lib/state/server/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);
vi.mock('$lib/components/admin', async () => ({
  UserList: (await import('./RolePageUserListMock.svelte')).default
}));
vi.mock('$lib/ui/Panel.svelte', async () => ({
  default: (await import('./RolePageSnippetMock.svelte')).default
}));
vi.mock('$lib/components/rbac/RoleAssignmentRoster.svelte', async () => ({
  default: (await import('./RolePageSnippetMock.svelte')).default
}));
vi.mock('$lib/ui', async () => ({
  DetailItem: (await import('$lib/ui/DetailItem.svelte')).default,
  DetailList: (await import('$lib/ui/DetailList.svelte')).default,
  PaneHeader: (await import('$lib/ui/PaneHeader.svelte')).default,
  PageTitle: (await import('$lib/ui/PageTitle.svelte')).default,
  LoadingDots: (await import('$lib/ui/LoadingDots.svelte')).default,
  Panel: (await import('$lib/ui/Panel.svelte')).default,
  Hint: (await import('./RolePageSnippetMock.svelte')).default,
  TabNav: (await import('$lib/ui/TabNav.svelte')).default,
  ConfirmDialog: (await import('./RolePageSnippetMock.svelte')).default,
  PaneContent: (await import('./RolePageSnippetMock.svelte')).default
}));
vi.mock('$lib/components/rbac', async () => ({
  DeleteRoleModal: (await import('./RolePageDeleteMock.svelte')).default,
  RolePermissionsMatrix: (await import('./RolePagePermissionMatrixMock.svelte')).default
}));
vi.mock('$lib/ui/PaneHeader.svelte', async () => ({
  default: (await import('./RolePageSnippetMock.svelte')).default
}));
vi.mock('$lib/ui/PageTitle.svelte', async () => ({
  default: (await import('./RolePageSnippetMock.svelte')).default
}));
vi.mock('$lib/ui/toast', () => ({
  toast: { success: vi.fn(), error: vi.fn() }
}));

let activeRoleName = $state('role-a');
let server: TestServerScope;

import RolePage from './RolePage.svelte';

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((resolvePromise) => {
    resolve = resolvePromise;
  });
  return { promise, resolve };
}

function role(name: string, displayName: string, description: string): ServerRole {
  return {
    name,
    displayName,
    description,
    isSystem: false,
    position: 1,
    pingable: false
  };
}

function details(name: string, displayName: string, description: string): RoleDetails {
  return {
    roles: [],
    role: role(name, displayName, description),
    viewerCanManageRoles: true,
    viewerCanAssignRoles: true
  };
}

async function settle(): Promise<void> {
  await Promise.resolve();
  await Promise.resolve();
  await Promise.resolve();
  flushSync();
}

describe('role management page identity', () => {
  beforeEach(() => {
    queryClient.clear();
    vi.clearAllMocks();
    activeRoleName = 'role-a';
    server = createTestServerScope({
      serverId: 'origin',
      api: {
        listAdminRoles: async () => ({ roles: [{ name: 'owner', requiresShieldMode: true }] }),
        getRole: mocks.getRole,
        listMembers: mocks.listMembers,
        updateRole: mocks.updateRole,
        deleteRole: mocks.deleteRole
      }
    });
    mocks.listMembers.mockImplementation((name: string) =>
      Promise.resolve({
        users: [
          {
            id: `${name}-user`,
            login: `${name}-user`,
            displayName: `${name === 'role-a' ? 'Role A' : 'Role B'} User`,
            isBot: false
          }
        ],
        totalCount: 1,
        hasMore: false
      })
    );
  });

  it('shows role metadata and links to separate members and permissions sections', async () => {
    mocks.getRole.mockResolvedValue(details('role-a', 'Role A', ''));
    const { container } = render(RolePage);
    await vi.waitFor(() => expect(container.querySelector('#displayName')).not.toBeNull());
    const nav = container.querySelector('nav')!;
    expect([...nav.querySelectorAll('a')].map((link) => link.textContent?.trim())).toEqual([
      'Role',
      'Members',
      'Permissions'
    ]);
    expect(nav.querySelector('[aria-current="page"]')?.getAttribute('href')).toBe(
      '/chat/origin/manage/server/roles/role-a'
    );
    expect(container.querySelector('[data-testid="role-users"]')).toBeNull();
    expect(container.querySelector('[data-testid="role-permissions"]')).toBeNull();
    expect(mocks.listMembers).not.toHaveBeenCalled();
  });

  it('shows only the permission matrix in the permissions section', async () => {
    mocks.getRole.mockResolvedValue(details('role-a', 'Role A', ''));
    const { container } = render(RolePage, { section: 'permissions' });
    await vi.waitFor(() =>
      expect(container.querySelector('[data-testid="role-permissions"]')).not.toBeNull()
    );
    expect(container.querySelector('input')).toBeNull();
    expect(container.querySelector('[data-testid="role-users"]')).toBeNull();
    expect(mocks.listMembers).not.toHaveBeenCalled();
    await vi.waitFor(() =>
      expect(container.querySelector('[aria-current="page"]')?.textContent?.trim()).toBe(
        'Permissions'
      )
    );
  });

  it('waits for role authority before mounting the permissions section', async () => {
    const pendingRole = deferred<RoleDetails>();
    mocks.getRole.mockReturnValue(pendingRole.promise);
    const { container } = render(RolePage, { section: 'permissions' });
    await vi.waitFor(() => expect(mocks.getRole).toHaveBeenCalledOnce());
    expect(container.querySelector('[data-testid="role-permissions"]')).toBeNull();

    pendingRole.resolve({ ...details('role-a', 'Role A', ''), viewerCanManageRoles: false });
    await vi.waitFor(() =>
      expect(container.textContent).toContain('You do not have permission to do that.')
    );
    expect(container.querySelector('[data-testid="role-permissions"]')).toBeNull();
    expect(container.querySelector('[data-testid="role-users"]')).toBeNull();
    expect(mocks.listMembers).not.toHaveBeenCalled();
  });

  it.each(['role', 'members', 'permissions'] as const)(
    'shows a failed role read in the %s section',
    async (section) => {
      mocks.getRole.mockRejectedValue(new ConnectError('Denied', Code.PermissionDenied));
      const { container } = render(RolePage, { section });
      await vi.waitFor(() =>
        expect(container.querySelector('[role="alert"]')?.textContent).toBe(
          'You do not have permission to do that.'
        )
      );
      expect(container.textContent).not.toContain('Role not found');
      expect(container.querySelector('[data-testid="role-permissions"]')).toBeNull();
      expect(mocks.listMembers).not.toHaveBeenCalled();
    }
  );

  it('shows automatic everyone membership without requesting a roster', async () => {
    activeRoleName = 'everyone';
    mocks.getRole.mockResolvedValue({
      ...details('everyone', 'Everyone', ''),
      viewerCanAssignRoles: false
    });
    const { container } = render(RolePage, { section: 'members' });
    await vi.waitFor(() =>
      expect(container.textContent).toContain(
        'All server members have the everyone role implicitly.'
      )
    );
    expect(container.querySelector('[aria-current="page"]')?.textContent?.trim()).toBe('Members');
    expect(mocks.listMembers).not.toHaveBeenCalled();
  });

  it('blocks section navigation when role metadata has unsaved changes', async () => {
    mocks.getRole.mockResolvedValue(details('role-a', 'Role A', ''));
    const { container } = render(RolePage);
    await vi.waitFor(() => expect(container.querySelector('#displayName')).not.toBeNull());
    const navigate = mocks.beforeNavigate.mock.calls.at(-1)![0];
    const cancel = vi.fn();
    const navigation = {
      type: 'link',
      to: { url: new URL('https://chatto.test/members') },
      cancel
    };
    navigate(navigation);
    expect(cancel).not.toHaveBeenCalled();

    const input = container.querySelector('#displayName') as HTMLInputElement;
    input.value = 'Unsaved name';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    flushSync();
    navigate(navigation);
    expect(cancel).toHaveBeenCalledOnce();
    expect(mocks.updateRole).not.toHaveBeenCalled();
  });

  it('shows the roster without exposing editors to a role assigner', async () => {
    mocks.getRole.mockResolvedValue({
      ...details('role-a', 'Role A', ''),
      viewerCanManageRoles: false
    });
    const { container } = render(RolePage);
    await vi.waitFor(() => expect(container.textContent).toContain('Role A User'));
    expect(container.textContent).not.toContain('You need');
    expect(container.querySelector('input')).toBeNull();
    expect(container.querySelector('[data-testid="role-permissions"]')).toBeNull();
  });

  it('loads member pages separately and fences a late page after a role switch', async () => {
    mocks.getRole.mockImplementation((name: string) => Promise.resolve(details(name, name, '')));
    const late = deferred<RoleMemberPage>();
    mocks.listMembers.mockImplementation((name: string, page: { offset: number }) => {
      if (name === 'role-a' && page.offset === 1) return late.promise;
      return Promise.resolve({
        users: [{ id: name, login: name, displayName: `${name} member`, isBot: false }],
        totalCount: name === 'role-a' ? 2 : 1,
        hasMore: name === 'role-a'
      });
    });
    const { container } = render(RolePage, { section: 'members' });
    await vi.waitFor(() => expect(container.textContent).toContain('role-a member'));
    (
      Array.from(container.querySelectorAll('button')).find(
        (button) => button.textContent === 'Load next test page'
      ) as HTMLButtonElement
    ).click();
    await vi.waitFor(() =>
      expect(mocks.listMembers).toHaveBeenCalledWith(
        'role-a',
        { limit: 20, offset: 1 },
        expect.objectContaining({ signal: expect.any(AbortSignal) })
      )
    );
    activeRoleName = 'role-b';
    flushSync();
    await vi.waitFor(() => expect(container.textContent).toContain('role-b member'));
    late.resolve({
      users: [{ id: 'late', login: 'late', displayName: 'Late A member', isBot: false }],
      totalCount: 2,
      hasMore: false
    });
    await settle();
    expect(container.textContent).not.toContain('Late A member');
    expect(container.textContent).not.toContain('role-a member');
  });

  it('does not request or render a roster without assignment authority', async () => {
    mocks.getRole.mockResolvedValue({
      ...details('role-a', 'Role A', ''),
      viewerCanAssignRoles: false
    });
    const { container } = render(RolePage);
    await vi.waitFor(() => expect(container.querySelector('#displayName')).not.toBeNull());
    expect(mocks.listMembers).not.toHaveBeenCalled();
    expect(container.querySelector('[data-testid="role-users"]')).toBeNull();
  });

  it('does not let a delayed role response overwrite a reused route', async () => {
    const roleA = deferred<RoleDetails>();
    const roleB = deferred<RoleDetails>();
    mocks.getRole.mockImplementation((name: string) =>
      name === 'role-a' ? roleA.promise : roleB.promise
    );

    const { container } = render(RolePage);
    await vi.waitFor(() =>
      expect(mocks.getRole).toHaveBeenCalledWith(
        'role-a',
        expect.objectContaining({ signal: expect.any(AbortSignal) })
      )
    );

    activeRoleName = 'role-b';
    flushSync();
    await vi.waitFor(() =>
      expect(mocks.getRole).toHaveBeenCalledWith(
        'role-b',
        expect.objectContaining({ signal: expect.any(AbortSignal) })
      )
    );

    roleB.resolve(details('role-b', 'Role B', 'Role B description'));
    await settle();
    expect(container.querySelector('dd')?.textContent).toBe('role-b');
    expect((container.querySelector('#displayName') as HTMLInputElement).value).toBe('Role B');
    expect((container.querySelector('#description') as HTMLTextAreaElement).value).toBe(
      'Role B description'
    );
    expect(container.querySelector('[data-testid="role-users"]')).toBeNull();

    roleA.resolve(details('role-a', 'Role A', 'Role A description'));
    await settle();
    expect(container.querySelector('dd')?.textContent).toBe('role-b');
    expect((container.querySelector('#displayName') as HTMLInputElement).value).toBe('Role B');
    expect(container.querySelector('[data-testid="role-users"]')).toBeNull();
  });

  it('reuses a fresh cached role snapshot after remounting', async () => {
    queryClient.setQueryData(
      adminQueryKeys.role(server.scope, 'role-a'),
      details('role-a', 'Cached Role', 'Cached description')
    );

    const first = render(RolePage);
    await settle();
    expect(first.container.querySelector('dd')?.textContent).toBe('role-a');
    expect((first.container.querySelector('#displayName') as HTMLInputElement).value).toBe(
      'Cached Role'
    );
    first.unmount();

    const second = render(RolePage);
    await settle();
    expect((second.container.querySelector('#description') as HTMLTextAreaElement).value).toBe(
      'Cached description'
    );
    expect(mocks.getRole).not.toHaveBeenCalled();
  });

  it('invalidates the cached permission tier after role metadata changes', async () => {
    const tierKey = adminQueryKeys.permissionTiers(server.scope);
    queryClient.setQueryData(tierKey, { roles: [] });
    mocks.getRole.mockResolvedValue(details('role-a', 'Role A', 'Original description'));
    mocks.updateRole.mockResolvedValue(role('role-a', 'Role A updated', 'Original description'));
    const { container } = render(RolePage);
    await vi.waitFor(() => expect(container.querySelector('#displayName')).not.toBeNull());

    const displayName = container.querySelector('#displayName') as HTMLInputElement;
    displayName.value = 'Role A updated';
    displayName.dispatchEvent(new Event('input', { bubbles: true }));
    flushSync();
    const form = container.querySelector('form')!;
    expect(form.querySelector('button[type="submit"]')).toHaveClass('btn-action');
    form.requestSubmit();

    await vi.waitFor(() => expect(mocks.updateRole).toHaveBeenCalledOnce());
    expect(queryClient.getQueryState(tierKey)?.isInvalidated).toBe(true);
    expect(
      queryClient.getQueryData<RoleDetails>(adminQueryKeys.role(server.scope, 'role-a'))?.role
        ?.displayName
    ).toBe('Role A updated');
  });

  it('saves checkboxes only after submission and sends only changed fields', async () => {
    mocks.getRole.mockResolvedValue(details('role-a', 'Role A', ''));
    mocks.updateRole.mockResolvedValue({
      ...role('role-a', 'Role A', ''),
      pingable: true,
      requiresShieldMode: true
    });
    const { container } = render(RolePage);
    await vi.waitFor(() => expect(container.querySelector('#requires-shield-mode')).not.toBeNull());
    const shield = container.querySelector<HTMLInputElement>('#requires-shield-mode')!;
    const submit = container.querySelector<HTMLButtonElement>('form button[type="submit"]')!;
    expect(submit.disabled).toBe(true);
    shield.click();
    container.querySelector<HTMLInputElement>('#pingable')!.click();
    await settle();
    expect(mocks.updateRole).not.toHaveBeenCalled();
    submit.click();
    await vi.waitFor(() =>
      expect(mocks.updateRole).toHaveBeenCalledExactlyOnceWith({
        name: 'role-a',
        pingable: true,
        requiresShieldMode: true
      })
    );
    await vi.waitFor(() => expect(shield.disabled).toBe(false));
    expect(shield.checked).toBe(true);
    expect(submit.disabled).toBe(true);
  });

  it('discards all edits without a request', async () => {
    mocks.getRole.mockResolvedValue(details('role-a', 'Role A', 'Original description'));
    const { container } = render(RolePage);
    await vi.waitFor(() => expect(container.querySelector('#displayName')).not.toBeNull());
    const displayName = container.querySelector<HTMLInputElement>('#displayName')!;
    const pingable = container.querySelector<HTMLInputElement>('#pingable')!;
    const discard = [...container.querySelectorAll('button')].find(
      (button) => button.textContent?.trim() === 'Discard changes'
    )!;
    expect(discard.disabled).toBe(true);
    displayName.value = 'Draft';
    displayName.dispatchEvent(new Event('input', { bubbles: true }));
    pingable.click();
    await settle();
    discard.click();
    await settle();
    expect(displayName.value).toBe('Role A');
    expect(pingable.checked).toBe(false);
    expect(discard.disabled).toBe(true);
    expect(mocks.updateRole).not.toHaveBeenCalled();
  });

  it('keeps the draft after a failed save', async () => {
    mocks.getRole.mockResolvedValue(details('role-a', 'Role A', ''));
    mocks.updateRole.mockRejectedValue(new ConnectError('Denied', Code.PermissionDenied));
    const { container } = render(RolePage);
    await vi.waitFor(() => expect(container.querySelector('#pingable')).not.toBeNull());
    container.querySelector<HTMLInputElement>('#pingable')!.click();
    await settle();
    container.querySelector<HTMLButtonElement>('form button[type="submit"]')!.click();
    await vi.waitFor(() => expect(container.querySelector('[role="alert"]')).not.toBeNull());
    expect(container.querySelector<HTMLInputElement>('#pingable')!.checked).toBe(true);
    expect(container.querySelector<HTMLButtonElement>('form button[type="submit"]')!.disabled).toBe(
      false
    );
  });

  it('offers no form for the everyone role', async () => {
    activeRoleName = 'everyone';
    const everyone = details('everyone', 'Everyone', '');
    mocks.getRole.mockResolvedValue({ ...everyone, role: { ...everyone.role!, isSystem: true } });
    const { container } = render(RolePage);
    await vi.waitFor(() => expect(container.querySelector('#requires-shield-mode')).not.toBeNull());
    expect(container.querySelector<HTMLInputElement>('#requires-shield-mode')!.disabled).toBe(true);
    expect(container.querySelector('form')).toBeNull();
  });

  it('removes a deleted role query and invalidates its derived caches', async () => {
    const tierKey = adminQueryKeys.permissionTiers(server.scope);
    const roleKey = adminQueryKeys.rolePermissions(server.scope, 'role-a');
    const roleDetailsKey = adminQueryKeys.role(server.scope, 'role-a');
    const userKey = adminQueryKeys.userPermissions(server.scope, 'user-a');
    queryClient.setQueryData(tierKey, { roles: [] });
    queryClient.setQueryData(roleKey, { roleName: 'role-a' });
    queryClient.setQueryData(roleDetailsKey, details('role-a', 'Role A', 'Description'));
    queryClient.setQueryData(userKey, { userId: 'user-a' });
    mocks.getRole.mockResolvedValue(details('role-a', 'Role A', 'Description'));
    mocks.deleteRole.mockResolvedValue(true);
    const { container } = render(RolePage);
    await vi.waitFor(() => expect(container.querySelector('#displayName')).not.toBeNull());

    const openDelete = [...container.querySelectorAll('button')].find(
      (button) => button.textContent?.trim() === 'Delete role'
    )!;
    openDelete.click();
    flushSync();
    (container.querySelector('[data-testid="confirm-role-delete"]') as HTMLButtonElement).click();

    await vi.waitFor(() => expect(mocks.deleteRole).toHaveBeenCalledWith('role-a'));
    expect(queryClient.getQueryData(roleKey)).toBeUndefined();
    expect(queryClient.getQueryData(roleDetailsKey)).toBeUndefined();
    expect(queryClient.getQueryState(tierKey)?.isInvalidated).toBe(true);
    expect(queryClient.getQueryState(userKey)?.isInvalidated).toBe(true);
  });
});
