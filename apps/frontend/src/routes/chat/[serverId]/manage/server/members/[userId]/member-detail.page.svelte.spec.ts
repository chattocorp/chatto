import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { page, userEvent } from 'vitest/browser';
import { flushSync } from 'svelte';
import { render } from 'vitest-browser-svelte';
import type { UserSummary } from '@chatto/client/api/users';
import type { AdminMember, AdminMemberDetails, AdminRoleMutationResult } from '$lib/api/adminUsers';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { setReactiveLocale } from '$lib/i18n/state.svelte';
import { adminQueryKeys } from '$lib/query/admin';
import { removeRegisteredAdminUserQueries } from '$lib/query/cacheRegistry';
import { queryClient } from '$lib/query/client';
import { createTestServerScope, type TestServerScope } from '$lib/test-utils/serverScope.svelte';

const mocks = vi.hoisted(() => ({
  beforeNavigate: vi.fn(),
  goto: vi.fn(),
  toastSuccess: vi.fn(),
  toastError: vi.fn()
}));

vi.mock('$app/navigation', async (importOriginal) => ({
  ...(await importOriginal<typeof import('$app/navigation')>()),
  beforeNavigate: mocks.beforeNavigate,
  goto: mocks.goto
}));

vi.mock('$app/state', () => ({
  page: {
    get params() {
      return { userId: routeUserId };
    },
    get route() {
      return { id: routeId };
    }
  }
}));

vi.mock(
  '$lib/state/server/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

// Page titles are tested separately from this page's partial route/server fixtures.
vi.mock('$lib/render/pageTitle', () => ({ formatPageTitle: () => 'Chatto' }));

const api = {
  deleteUser: vi.fn(),
  getMember: vi.fn(),
  updateUserProfile: vi.fn(),
  clearUsernameCooldown: vi.fn(),
  changeUserPassword: vi.fn(),
  setUserDeactivated: vi.fn(),
  assignRole: vi.fn(),
  revokeRole: vi.fn(),
  uploadAvatar: vi.fn(),
  deleteAvatar: vi.fn()
};
let server: TestServerScope;
let routeUserId = $state('alice');
let routeId = $state('/chat/[serverId]/manage/server/members/[userId]/(sections)');

type Section = 'profile' | 'account' | 'roles' | 'permissions';

function renderSection(section: Section) {
  routeId =
    section === 'profile'
      ? '/chat/[serverId]/manage/server/members/[userId]/(sections)'
      : `/chat/[serverId]/manage/server/members/[userId]/(sections)/${section}`;
  return render(MemberDetailTestHarness, { props: { section } });
}

vi.mock('$lib/components/rbac', async () => ({
  UserPermissionsMatrix: (await import('./MemberPermissionsMatrixMock.svelte')).default
}));

vi.mock('$lib/state/userProfiles.svelte', () => ({
  getLiveBotOwnerUserId: (_userId: string, fallback: string | null) => fallback,
  getLiveBio: () => null,
  getLiveTimezone: () => null,
  getLiveLogin: (_userId: string, login: string) => login,
  getLiveAvatarUrl: (_userId: string, avatarUrl: string | null) => avatarUrl,
  getLiveCustomStatus: () => null
}));

vi.mock('$lib/ui/toast', () => ({
  toast: { success: mocks.toastSuccess, error: mocks.toastError }
}));

import MemberDetailTestHarness from './MemberDetailTestHarness.svelte';
import MemberOverviewPanel from './MemberOverviewPanel.svelte';

function member(id: string, overrides: Partial<AdminMember> = {}): AdminMember {
  return {
    id,
    login: id,
    displayName: id.toUpperCase(),
    avatarUrl: null,
    roles: ['everyone'],
    createdAt: '2026-01-01T12:00:00Z',
    deleted: false,
    hasVerifiedEmail: false,
    verifiedEmails: [],
    primaryVerifiedEmail: null,
    viewerCanDeleteAccount: true,
    lastLoginChange: null,
    ...overrides
  };
}

function details(value: AdminMember): AdminMemberDetails {
  return {
    member: value,
    roles: [
      {
        name: 'everyone',
        displayName: 'Everyone',
        position: 0
      },
      {
        name: 'admin',
        displayName: 'Admin',
        position: 1
      }
    ],
    availablePermissions: [],
    viewerCanAssignRoles: true,
    viewerCanManageRoles: true,
    viewerCanManageUserPermissions: true,
    assignableRoleNames: null,
    revocableRoleNames: null
  };
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: Error) => void;
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
}

async function settle(): Promise<void> {
  await vi.waitFor(() => {
    expect(queryClient.isFetching()).toBe(0);
    expect(queryClient.isMutating()).toBe(0);
  });
  flushSync();
}

function setInput(input: HTMLInputElement, value: string): void {
  input.value = value;
  input.dispatchEvent(new Event('input', { bubbles: true }));
  flushSync();
}

function buttonByText(root: ParentNode, text: string): HTMLButtonElement {
  const button = [...root.querySelectorAll('button')].find(
    (candidate) => candidate.textContent?.trim() === text
  );
  if (!(button instanceof HTMLButtonElement)) throw new Error(`Button not found: ${text}`);
  return button;
}

describe('server member detail queries', () => {
  afterEach(() => vi.restoreAllMocks());
  beforeEach(async () => {
    queryClient.clear();
    vi.clearAllMocks();
    routeUserId = 'alice';
    server = createTestServerScope({
      viewer: { id: 'viewer' },
      api,
      permissions: { canAdminViewUsers: true, canAdminManageAccounts: true }
    });
    api.getMember.mockImplementation((userId: string) => Promise.resolve(details(member(userId))));
    api.updateUserProfile.mockImplementation(
      (userId: string, { login, displayName }: { login?: string; displayName?: string }) =>
        Promise.resolve({
          id: userId,
          login: login ?? userId,
          displayName: displayName ?? userId.toUpperCase(),
          deleted: false,
          avatarUrl: null
        } satisfies UserSummary)
    );
    api.clearUsernameCooldown.mockResolvedValue(true);
    api.changeUserPassword.mockImplementation((userId: string) => Promise.resolve(member(userId)));
    api.assignRole.mockImplementation((userId: string) =>
      Promise.resolve({
        changed: true,
        member: member(userId, { roles: ['everyone', 'admin'] })
      } satisfies AdminRoleMutationResult)
    );
    api.revokeRole.mockResolvedValue({ changed: true, member: null });
    api.uploadAvatar.mockImplementation((userId: string) =>
      Promise.resolve({ id: userId, avatarUrl: '/avatar.webp' })
    );
    api.deleteAvatar.mockImplementation((userId: string) =>
      Promise.resolve({ id: userId, avatarUrl: null })
    );
    await loadLocaleMessages('en-GB');
    setReactiveLocale('en-GB');
  });

  it.each([
    { canViewMemberEmails: true, verifiedEmails: ['member@example.test'] },
    { canViewMemberEmails: true, verifiedEmails: ['first@example.test', 'second@example.test'] },
    { canViewMemberEmails: false, verifiedEmails: ['hidden@example.test'] },
    { canViewMemberEmails: true, verifiedEmails: [] }
  ])(
    'offers copying only for visible email addresses: %j',
    async ({ canViewMemberEmails, verifiedEmails }) => {
      const writeText = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue(undefined);
      const { container } = render(MemberOverviewPanel, {
        member: member('alice', { verifiedEmails }),
        roles: [],
        canViewMemberEmails
      });
      const buttons = container.querySelectorAll<HTMLButtonElement>(
        'button[aria-label="Copy to clipboard"]'
      );
      const canCopyEmail = canViewMemberEmails && verifiedEmails.length > 0;
      expect(buttons).toHaveLength(canCopyEmail ? 2 : 1);
      if (canCopyEmail) {
        await userEvent.click(buttons[1]);
        expect(writeText).toHaveBeenCalledWith(verifiedEmails.join(', '));
      } else {
        expect(writeText).not.toHaveBeenCalled();
        if (!canViewMemberEmails) expect(container.textContent).not.toContain(verifiedEmails[0]);
      }
    }
  );

  it('marks a bot account in the member overview', async () => {
    api.getMember.mockResolvedValueOnce(details(member('helper_bot', { isBot: true })));

    const rendered = renderSection('profile');
    await settle();

    expect(rendered.container.querySelector('[data-testid="bot-badge"]')).toBeTruthy();
    expect(rendered.container.textContent).toContain('bot');
    expect(rendered.container.textContent).not.toContain('Email not verified');
    expect(rendered.container.textContent).not.toContain('Deletion allowed');
    expect(rendered.container.textContent).not.toContain('Set password');
    expect(rendered.container.textContent).not.toContain('Role assignments');
  });

  it('reuses cached member details when revisiting a user in the same session', async () => {
    const rendered = renderSection('profile');
    await settle();
    expect(rendered.container.textContent).toContain('ALICE');

    routeUserId = 'bob';
    flushSync();
    await settle();
    expect(rendered.container.textContent).toContain('BOB');

    routeUserId = 'alice';
    flushSync();
    await settle();

    expect(api.getMember).toHaveBeenCalledTimes(2);
    expect(rendered.container.textContent).toContain('ALICE');
  });

  it('ignores an older member response after the route changes', async () => {
    const alice = deferred<AdminMemberDetails>();
    api.getMember.mockReturnValueOnce(alice.promise).mockResolvedValueOnce(details(member('bob')));
    const rendered = renderSection('profile');
    await vi.waitFor(() => expect(api.getMember).toHaveBeenCalledOnce());

    routeUserId = 'bob';
    flushSync();
    await settle();
    alice.resolve(details(member('alice')));
    await settle();

    expect(rendered.container.textContent).toContain('BOB');
    expect(rendered.container.textContent).not.toContain('ALICE');
  });

  it('keeps a realtime-removed member cleared without refetching', async () => {
    const rendered = renderSection('profile');
    await settle();
    expect(rendered.container.textContent).toContain('ALICE');

    removeRegisteredAdminUserQueries('server-1', 'alice');
    flushSync();
    await settle();

    expect(rendered.container.textContent).toContain('Member not found');
    expect(rendered.container.textContent).not.toContain('ALICE');
    expect(api.getMember).toHaveBeenCalledOnce();
  });

  it('offers account deletion only to authorised viewers of other human members', async () => {
    // user.delete-any is independent from user.manage-accounts. The backend
    // expresses the former through viewerCanDeleteAccount.
    server.permissions.canAdminManageAccounts = false;
    const rendered = renderSection('account');
    await settle();
    expect(rendered.container.textContent).toContain('Danger zone');
    expect(rendered.container.textContent).toContain('Delete account');
    expect(rendered.container.textContent).not.toContain('Identity Settings');

    api.getMember.mockResolvedValueOnce(details(member('helper_bot', { isBot: true })));
    routeUserId = 'helper_bot';
    flushSync();
    await settle();
    expect(rendered.container.textContent).not.toContain('Danger zone');
  });

  it('updates identity and related cached member details', async () => {
    const rendered = renderSection('account');
    await settle();
    setInput(rendered.container.querySelector('#member-login') as HTMLInputElement, 'renamed');
    buttonByText(rendered.container, 'Save changes').click();
    await settle();

    expect(api.updateUserProfile).toHaveBeenCalledWith('alice', { login: 'renamed' });
    const cached = queryClient.getQueryData<AdminMemberDetails>(
      adminQueryKeys.member(server.scope, 'alice')
    );
    expect(cached?.member?.login).toBe('renamed');
  });

  it('does not send back an untouched identity field that changed during the edit', async () => {
    const rendered = renderSection('account');
    await settle();
    setInput(rendered.container.querySelector('#member-login') as HTMLInputElement, 'renamed');
    // A realtime admin refresh delivers the member's own display-name change.
    queryClient.setQueryData(
      adminQueryKeys.member(server.scope, 'alice'),
      details(member('alice', { displayName: 'Changed Elsewhere' }))
    );
    flushSync();
    await vi.waitFor(() => expect(rendered.container.textContent).toContain('Changed Elsewhere'));
    buttonByText(rendered.container, 'Save changes').click();
    await settle();

    expect(api.updateUserProfile).toHaveBeenCalledWith('alice', { login: 'renamed' });
  });

  it('discards identity edits and warns before leaving only while there are edits', async () => {
    const { container } = renderSection('account');
    await settle();
    const input = container.querySelector('#member-login') as HTMLInputElement;
    const discard = buttonByText(container, 'Discard changes');
    const navigate = mocks.beforeNavigate.mock.calls.at(-1)![0];
    const cancel = vi.fn();
    expect(discard.disabled).toBe(true);
    setInput(input, 'renamed');
    navigate({ type: 'leave', cancel });
    expect(cancel).toHaveBeenCalledOnce();

    discard.click();
    flushSync();
    expect(input.value).toBe('alice');
    expect(discard.disabled).toBe(true);
    navigate({ type: 'leave', cancel });
    expect(cancel).toHaveBeenCalledOnce();
    expect(api.updateUserProfile).not.toHaveBeenCalled();
  });

  it('keeps identity edits and shows the error after a failed save', async () => {
    api.updateUserProfile.mockRejectedValueOnce(new Error('Username taken'));
    const { container } = renderSection('account');
    await settle();
    const input = container.querySelector('#member-login') as HTMLInputElement;
    setInput(input, 'renamed');
    buttonByText(container, 'Save changes').click();
    await vi.waitFor(() => expect(container.textContent).toContain('Username taken'));
    await vi.waitFor(() => expect(input.disabled).toBe(false));
    expect(input.value).toBe('renamed');
  });

  it('does not let unsaved edits stop the navigation after an account deletion', async () => {
    api.deleteUser.mockResolvedValue(undefined);
    const cancel = vi.fn();
    const { container } = renderSection('account');
    await settle();
    setInput(container.querySelector('#member-login') as HTMLInputElement, 'renamed');
    const navigate = mocks.beforeNavigate.mock.calls.at(-1)![0];
    mocks.goto.mockImplementationOnce(async () => navigate({ type: 'goto', cancel }));
    buttonByText(container, 'Delete account').click();
    flushSync();
    const confirm = document.querySelector('#member-delete-confirm') as HTMLInputElement;
    setInput(confirm, 'alice');
    confirm.closest('form')!.requestSubmit();
    await vi.waitFor(() => expect(mocks.goto).toHaveBeenCalledOnce());
    expect(cancel).not.toHaveBeenCalled();
  });

  it('uploads the selected member avatar and updates the detail cache', async () => {
    const rendered = renderSection('profile');
    await settle();
    const file = new File([new Uint8Array([137, 80, 78, 71])], 'member.png', {
      type: 'image/png'
    });
    const input = rendered.container.querySelector('input[type="file"]') as HTMLInputElement;
    Object.defineProperty(input, 'files', { configurable: true, value: [file] });
    input.dispatchEvent(new Event('change', { bubbles: true }));

    await vi.waitFor(() => expect(api.uploadAvatar).toHaveBeenCalledWith('alice', file));
    await settle();
    const cached = queryClient.getQueryData<AdminMemberDetails>(
      adminQueryKeys.member(server.scope, 'alice')
    );
    expect(cached?.member?.avatarUrl).toBe('/avatar.webp');
  });

  it.each([375, 1280])(
    'keeps password resets independent of profile editing at %i px',
    async (width) => {
      await page.viewport(width, 844);
      const rendered = renderSection('account');
      await settle();
      expect(rendered.container.querySelector('#admin-member-password')).toBeNull();
      server.permissions.canAdminManageAccounts = false;
      server.permissions.canAdminManageIdentities = true;
      await settle();
      const form = rendered.container.querySelector('#admin-member-password')?.closest('form');
      expect(form).toBeTruthy();
      expect(form?.classList.contains('border-t')).toBe(false);
      expect(rendered.container.querySelector('#member-login')).toBeNull();
    }
  );

  it('sets a password and clears the username cooldown through mutations', async () => {
    server.permissions.canAdminManageIdentities = true;
    api.getMember.mockResolvedValueOnce(
      details(member('alice', { lastLoginChange: new Date().toISOString() }))
    );
    const rendered = renderSection('account');
    await settle();

    buttonByText(rendered.container, 'Reset cooldown').click();
    await settle();
    expect(api.clearUsernameCooldown).toHaveBeenCalledWith('alice');

    setInput(
      rendered.container.querySelector('#admin-member-password') as HTMLInputElement,
      'new-password'
    );
    setInput(
      rendered.container.querySelector('#admin-member-password-confirm') as HTMLInputElement,
      'new-password'
    );
    buttonByText(rendered.container, 'Set password').click();
    await settle();

    expect(api.changeUserPassword).toHaveBeenCalledWith('alice', 'new-password');
  });

  it('updates roles and invalidates the related permission snapshots', async () => {
    const userPermissionsKey = adminQueryKeys.userPermissions(server.scope, 'alice');
    queryClient.setQueryData(userPermissionsKey, { marker: true });
    const rendered = renderSection('roles');
    await settle();

    (rendered.container.querySelector('#role-assignment-admin') as HTMLInputElement).click();
    await settle();

    expect(api.assignRole).toHaveBeenCalledWith('alice', 'admin');
    expect(queryClient.getQueryState(userPermissionsKey)?.isInvalidated).toBe(true);
    expect(rendered.container.textContent).toContain('Admin');
  });

  it('allows a new member role change while the previous member mutation is pending', async () => {
    const aliceRole = deferred<AdminRoleMutationResult>();
    api.assignRole.mockReturnValueOnce(aliceRole.promise).mockResolvedValueOnce({
      changed: true,
      member: member('bob', { roles: ['everyone', 'admin'] })
    });
    const rendered = renderSection('roles');
    await settle();

    (rendered.container.querySelector('#role-assignment-admin') as HTMLInputElement).click();
    await vi.waitFor(() => expect(api.assignRole).toHaveBeenCalledOnce());

    routeUserId = 'bob';
    flushSync();
    await vi.waitFor(() => expect(queryClient.isFetching()).toBe(0));
    flushSync();
    (rendered.container.querySelector('#role-assignment-admin') as HTMLInputElement).click();

    await vi.waitFor(() => expect(api.assignRole).toHaveBeenCalledTimes(2));
    await vi.waitFor(() => {
      const bob = queryClient.getQueryData<AdminMemberDetails>(
        adminQueryKeys.member(server.scope, 'bob')
      );
      expect(bob?.member?.roles).toContain('admin');
    });

    aliceRole.resolve({
      changed: true,
      member: member('alice', { roles: ['everyone', 'admin'] })
    });
    await settle();
    expect(rendered.container.textContent).toContain('BOB');
  });

  it('does not apply a mutation result after navigating to another member', async () => {
    const update = deferred<UserSummary>();
    api.updateUserProfile.mockReturnValueOnce(update.promise);
    const rendered = renderSection('account');
    await settle();
    setInput(rendered.container.querySelector('#member-login') as HTMLInputElement, 'renamed');
    buttonByText(rendered.container, 'Save changes').click();
    await vi.waitFor(() => expect(api.updateUserProfile).toHaveBeenCalledOnce());

    routeUserId = 'bob';
    flushSync();
    await vi.waitFor(() => expect(queryClient.isFetching()).toBe(0));
    flushSync();
    expect(rendered.container.textContent).toContain('BOB');
    update.resolve({
      id: 'alice',
      login: 'renamed',
      displayName: 'ALICE',
      deleted: false,
      avatarUrl: null
    });
    await settle();

    const bob = queryClient.getQueryData<AdminMemberDetails>(
      adminQueryKeys.member(server.scope, 'bob')
    );
    expect(bob?.member?.login).toBe('bob');
    expect(rendered.container.textContent).toContain('BOB');
    expect(rendered.container.textContent).not.toContain('renamed');
  });
  function sectionLinks(root: ParentNode) {
    return [...root.querySelectorAll('nav[aria-label="Member sections"] a')].map((link) => ({
      label: link.textContent?.trim(),
      current: link.getAttribute('aria-current')
    }));
  }

  it('confirms deactivation and offers reactivation without deletion permission', async () => {
    api.getMember.mockResolvedValue(
      details(member('alice', { viewerCanDeleteAccount: false, viewerCanChangeDeactivation: true }))
    );
    api.setUserDeactivated.mockResolvedValue(
      member('alice', {
        viewerCanDeleteAccount: false,
        viewerCanChangeDeactivation: true,
        deactivated: true
      })
    );
    const rendered = renderSection('account');
    await settle();
    await rendered.getByRole('button', { name: 'Deactivate account', exact: true }).click();
    expect(api.setUserDeactivated).not.toHaveBeenCalled();
    const dialog = rendered.getByRole('dialog');
    await expect.element(dialog).toHaveTextContent('Their data will remain intact.');
    await dialog.getByRole('button', { name: 'Deactivate account', exact: true }).click();
    await settle();
    expect(api.setUserDeactivated).toHaveBeenCalledWith('alice', true);
    await expect
      .element(rendered.getByRole('button', { name: 'Reactivate account', exact: true }))
      .toBeVisible();
  });

  it('hides deactivation when the server does not authorize it', async () => {
    const rendered = renderSection('account');
    await settle();
    expect(rendered.container.textContent).not.toContain('Deactivate account');
  });

  it('offers every section to an account manager and marks the current one', async () => {
    const rendered = renderSection('roles');
    await settle();

    expect(sectionLinks(rendered.container)).toEqual([
      { label: 'Profile', current: null },
      { label: 'Account', current: null },
      { label: 'Roles', current: 'page' },
      { label: 'Permissions', current: null }
    ]);
  });

  it('offers only the sections that the viewer can use', async () => {
    server.permissions.canAdminManageAccounts = false;
    api.getMember.mockImplementation((userId: string) =>
      Promise.resolve({
        ...details(member(userId, { viewerCanDeleteAccount: false })),
        viewerCanManageUserPermissions: false
      })
    );
    const rendered = renderSection('profile');
    await settle();

    expect(sectionLinks(rendered.container)).toEqual([
      { label: 'Profile', current: 'page' },
      { label: 'Roles', current: null }
    ]);
  });

  it('hides the section tabs for a bot account', async () => {
    api.getMember.mockResolvedValueOnce(details(member('helper_bot', { isBot: true })));
    const rendered = renderSection('profile');
    await settle();

    expect(rendered.container.querySelector('nav[aria-label="Member sections"]')).toBeNull();
  });

  it('shows the permissions matrix in the permissions section', async () => {
    const rendered = renderSection('permissions');
    await settle();

    expect(rendered.container.querySelector('[data-testid="user-permissions"]')).not.toBeNull();
  });

  it('denies a section that the viewer cannot use', async () => {
    api.getMember.mockResolvedValueOnce(details(member('helper_bot', { isBot: true })));
    const rendered = renderSection('roles');
    await settle();

    expect(rendered.container.textContent).toContain(
      'You do not have permission to access this page.'
    );
    expect(rendered.container.textContent).not.toContain('Role assignments');
  });
});
