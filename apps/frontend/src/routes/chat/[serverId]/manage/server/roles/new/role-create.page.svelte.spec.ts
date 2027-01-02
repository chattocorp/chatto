import { beforeAll } from 'vitest';
import { loadLocaleMessages } from '$lib/i18n/messages';

// Standalone management components do not run the route catalog loader.
beforeAll(() => loadLocaleMessages('en-GB'));

import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { adminQueryKeys } from '$lib/query/admin';
import { queryClient } from '$lib/query/client';
import { createTestServerScope, type TestServerScope } from '$lib/test-utils/serverScope.svelte';

const mocks = vi.hoisted(() => ({
  listAdminRoles: vi.fn(),
  createRole: vi.fn(),
  goto: vi.fn()
}));

vi.mock('$app/navigation', () => ({ goto: mocks.goto }));
vi.mock('$app/paths', () => ({
  resolve: (path: string, params?: Record<string, string>) =>
    Object.entries(params ?? {}).reduce(
      (resolved, [key, value]) => resolved.replace(`[${key}]`, value),
      path
    )
}));
vi.mock('$lib/navigation', () => ({ serverIdToSegment: (serverId: string) => serverId }));
vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);
vi.mock('$lib/ui/Panel.svelte', async () => ({
  default: (await import('../[name]/RolePageSnippetMock.svelte')).default
}));
vi.mock('$lib/ui', async () => ({
  Panel: (await import('$lib/ui/Panel.svelte')).default,
  PaneHeader: (await import('$lib/ui/PaneHeader.svelte')).default,
  PageTitle: (await import('$lib/ui/PageTitle.svelte')).default,
  LoadingDots: (await import('$lib/ui/LoadingDots.svelte')).default,
  Pill: (await import('$lib/ui/Pill.svelte')).default,
  Hint: (await import('$lib/ui/Hint.svelte')).default,
  PaneContent: (await import('../[name]/RolePageSnippetMock.svelte')).default
}));
vi.mock('$lib/components/rbac', async () => ({
  RoleForm: (await import('./RoleCreateFormMock.svelte')).default
}));
vi.mock('$lib/ui/PaneHeader.svelte', async () => ({
  default: (await import('../[name]/RolePageSnippetMock.svelte')).default
}));
vi.mock('$lib/ui/PageTitle.svelte', async () => ({
  default: (await import('../[name]/RolePageSnippetMock.svelte')).default
}));

import RoleCreatePage from './+page.svelte';

let server: TestServerScope;

describe('role creation query invalidation', () => {
  beforeEach(() => {
    queryClient.clear();
    vi.clearAllMocks();
    server = createTestServerScope({
      serverId: 'origin',
      api: { listAdminRoles: mocks.listAdminRoles, createRole: mocks.createRole }
    });
    mocks.listAdminRoles.mockResolvedValue({
      roles: [{ name: 'owner', requiresShieldMode: true }],
      viewerCanManageRoles: true
    });
    mocks.createRole.mockResolvedValue({ name: 'moderator' });
  });

  it('invalidates the cached permission tier before navigating to the new role', async () => {
    const connection = server.scope.connection;
    const tierKey = adminQueryKeys.permissionTiers({ serverId: 'origin', connection });
    queryClient.setQueryData(tierKey, { roles: [] });
    const { container } = await render(RoleCreatePage);
    await vi.waitFor(() =>
      expect(container.querySelector('[data-testid="create-role"]')).not.toBeNull()
    );

    (container.querySelector('[data-testid="create-role"]') as HTMLButtonElement).click();

    await vi.waitFor(() =>
      expect(mocks.createRole).toHaveBeenCalledWith(
        expect.objectContaining({ requiresShieldMode: true })
      )
    );
    expect(queryClient.getQueryState(tierKey)?.isInvalidated).toBe(true);
    expect(mocks.goto).toHaveBeenCalledWith('/chat/origin/manage/server/roles/moderator');
  });

  it('reuses the cached role catalog capability snapshot', async () => {
    const connection = server.scope.connection;
    queryClient.setQueryData(adminQueryKeys.roleCatalog({ serverId: 'origin', connection }), {
      roles: [],
      viewerCanManageRoles: true,
      viewerCanAssignRoles: false
    });

    const { container } = await render(RoleCreatePage);
    await vi.waitFor(() =>
      expect(container.querySelector('[data-testid="create-role"]')).not.toBeNull()
    );

    expect(mocks.listAdminRoles).not.toHaveBeenCalled();
  });
});
