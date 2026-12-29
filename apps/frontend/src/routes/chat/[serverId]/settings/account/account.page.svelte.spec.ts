import '../../../../../app.css';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { page as browserPage } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import { flushSync } from 'svelte';
import { queryClient } from '$lib/query/client';
import { adminQueryKeys } from '$lib/query/admin';
import { settingsQueryKeys } from '$lib/query/settings';
import { createTestServerScope, type TestServerScope } from '$lib/test-utils/serverScope.svelte';
import AccountPage from './+page.svelte';
import {
  PasswordChangeAvailability,
  AccountDeletionAvailability
} from '@chatto/client/api/actionAvailability';

const mocks = vi.hoisted(() => ({
  listExternalIdentities: vi.fn(),
  listVerifiedEmails: vi.fn(),
  requestEmailVerification: vi.fn(),
  setPrimaryEmail: vi.fn(),
  beforeNavigate: vi.fn(),
  goto: vi.fn(),
  toastSuccess: vi.fn()
}));

const api = {
  changePassword: vi.fn().mockResolvedValue(undefined),
  listApiKeys: vi.fn().mockResolvedValue({ keys: [], roles: ['owner'] }),
  list: mocks.listExternalIdentities,
  listVerifiedEmails: mocks.listVerifiedEmails,
  requestEmailVerification: mocks.requestEmailVerification,
  setPrimaryEmail: mocks.setPrimaryEmail
};
let server: TestServerScope;

// Page titles are tested separately from this page's partial route/server fixtures.
vi.mock('$lib/render/pageTitle', () => ({ formatPageTitle: () => 'Chatto' }));

vi.mock('$app/navigation', async (importOriginal) => ({
  ...(await importOriginal<typeof import('$app/navigation')>()),
  beforeNavigate: mocks.beforeNavigate,
  goto: mocks.goto
}));

vi.mock(
  '$lib/state/server/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

vi.mock('$lib/ui/toast/toastState.svelte', async (importOriginal) => ({
  ...(await importOriginal<typeof import('$lib/ui/toast/toastState.svelte')>()),
  toast: { success: mocks.toastSuccess }
}));

async function settle(): Promise<void> {
  await Promise.resolve();
  await Promise.resolve();
  flushSync();
}

describe('Account settings page', () => {
  beforeEach(() => {
    sessionStorage.clear();
    mocks.listExternalIdentities.mockReset();
    mocks.listExternalIdentities.mockResolvedValue({ providers: [], linkedIdentities: [] });
    mocks.listVerifiedEmails.mockReset();
    mocks.listVerifiedEmails.mockResolvedValue([]);
    mocks.requestEmailVerification.mockReset();
    mocks.requestEmailVerification.mockResolvedValue(undefined);
    mocks.setPrimaryEmail.mockReset();
    mocks.beforeNavigate.mockReset();
    mocks.goto.mockReset();
    mocks.goto.mockResolvedValue(undefined);
    mocks.toastSuccess.mockReset();
    server = createTestServerScope({
      serverId: 'origin',
      api,
      viewer: {
        id: 'U123abcetc.',
        login: 'alice',
        displayName: 'Alice',
        hasPassword: true,
        viewerCanDeleteAccount: false
      }
    });
    queryClient.clear();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('refreshes personal keys after changing a password', async () => {
    Object.assign(server.scope.store.serverInfo, { supportsApiKeys: true });
    api.listApiKeys.mockResolvedValueOnce({
      keys: [{ id: 'one', name: 'Old integration', roles: [] }],
      roles: []
    });
    const page = render(AccountPage);
    await expect.element(page.getByText('Old integration')).toBeVisible();
    await expect.element(page.getByText(/also revokes all your personal API keys/)).toBeVisible();
    await page.getByLabelText('Current password', { exact: true }).fill('old-password');
    await page.getByLabelText('New password', { exact: true }).fill('new-password-123');
    await page.getByLabelText('Confirm password', { exact: true }).fill('new-password-123');
    await page.getByRole('button', { name: 'Change password', exact: true }).click();
    await expect.element(page.getByText('Old integration')).not.toBeInTheDocument();
  });

  it.each([375, 1280])('fits twenty keys and a long name at %i px', async (width) => {
    await browserPage.viewport(width, 840);
    Object.assign(server.scope.store.serverInfo, { supportsApiKeys: true });
    const name = 'x'.repeat(64);
    api.listApiKeys.mockResolvedValueOnce({
      keys: Array.from({ length: 20 }, (_, i) => ({
        id: String(i),
        name: i === 0 ? name : 'Integration ' + i,
        roles: []
      })),
      roles: []
    });
    const page = render(AccountPage);
    await expect.element(page.getByText(name)).toBeVisible();
    await expect.element(page.getByText('Integration 19')).toBeInTheDocument();
    await expect
      .element(page.getByRole('button', { name: 'Create API key' }))
      .not.toBeInTheDocument();
    const label = page.getByText(name).element();
    expect(label.getBoundingClientRect().right).toBeLessThanOrEqual(width);
  });

  it.each([375, 1280])('requires an expiry for protected roles at %i px', async (width) => {
    await browserPage.viewport(width, 840);
    Object.assign(server.scope.store.serverInfo, { supportsApiKeys: true });
    const page = render(AccountPage);
    await page.getByRole('button', { name: 'Create API key' }).click();
    await expect
      .element(document.querySelector<HTMLInputElement>('#personal-password'))
      .toBeVisible();
    await page.getByLabelText('Key name').fill('Automation');
    await page.getByText('owner', { exact: true }).click();
    await expect.element(page.getByLabelText('Expires')).toHaveAttribute('required');
  });

  it('shows the current user ID in account information', async () => {
    const { container, getByText } = render(AccountPage);
    await settle();

    expect(container.querySelectorAll('.panel-shell')).toHaveLength(4);
    await expect.element(getByText('User ID')).toBeVisible();
    await expect.element(getByText('U123abcetc.')).toBeVisible();
  });

  it.each([
    PasswordChangeAvailability.UNSPECIFIED,
    PasswordChangeAvailability.UNSUPPORTED_ACCOUNT,
    99 as PasswordChangeAvailability
  ])(
    'keeps password restriction %s disabled without borrowing another action reason',
    async (reason) => {
      server.currentUser.user!.actions = {
        changePassword: reason
      };
      const { getByLabelText, getByText } = render(AccountPage);
      await settle();
      await expect.element(getByLabelText('Current password', { exact: true })).toBeDisabled();
      await expect.element(getByText('This action is currently unavailable.')).toBeVisible();
    }
  );

  it('keeps password controls visible but disabled on SSO-only servers', async () => {
    server.scope.store.serverInfo.directLoginEnabled = false;
    const { getByRole, getByLabelText, getByText } = render(AccountPage);
    await settle();

    await expect.element(getByText(/You cannot add or change a password/)).toBeVisible();
    await expect.element(getByLabelText('Current password', { exact: true })).toBeDisabled();
    await expect.element(getByLabelText('New password', { exact: true })).toBeDisabled();
    await expect
      .element(getByRole('button', { name: 'Change password', exact: true }))
      .toBeDisabled();
  });

  it.each([AccountDeletionAvailability.UNSPECIFIED, 99 as AccountDeletionAvailability])(
    'does not use the legacy deletion grant for explicit state %s',
    async (deleteAccount) => {
      server.currentUser.user!.viewerCanDeleteAccount = true;
      server.currentUser.user!.actions = { deleteAccount };
      const { getByRole } = render(AccountPage);
      await settle();
      await expect
        .element(getByRole('button', { name: 'Delete account', exact: true }))
        .not.toBeInTheDocument();
    }
  );

  it.each([
    { deleteAccount: undefined, legacy: true },
    { deleteAccount: AccountDeletionAvailability.ALLOWED, legacy: false }
  ])(
    'uses the deletion decision, with a legacy fallback only for absence: $deleteAccount',
    async ({ deleteAccount, legacy }) => {
      server.currentUser.user!.viewerCanDeleteAccount = legacy;
      server.currentUser.user!.actions = { deleteAccount };
      const { getByRole } = render(AccountPage);
      await settle();
      await expect
        .element(getByRole('button', { name: 'Delete account', exact: true }))
        .toBeVisible();
    }
  );

  it('allows password input when direct login is enabled', async () => {
    const { getByLabelText, getByText } = render(AccountPage);
    await settle();

    await expect.element(getByLabelText('Current password', { exact: true })).toBeEnabled();
    await expect.element(getByText(/You cannot add or change a password/)).not.toBeInTheDocument();
  });

  it('keeps the add-password controls disabled for passwordless SSO accounts', async () => {
    server.scope.store.serverInfo.directLoginEnabled = false;
    server.currentUser.user = { ...server.currentUser.user!, hasPassword: false };
    const { getByRole, getByLabelText, getByText } = render(AccountPage);
    await settle();

    await expect.element(getByText(/You cannot add or change a password/)).toBeVisible();
    await expect.element(getByLabelText('New password', { exact: true })).toBeDisabled();
    await expect.element(getByRole('button', { name: 'Add password', exact: true })).toBeDisabled();
  });

  it('shows verified email addresses and their primary actions', async () => {
    mocks.listVerifiedEmails.mockResolvedValue([
      { email: 'alice@example.com', primary: true },
      { email: 'alice.secondary@example.com', primary: false }
    ]);

    const { container, getByRole, getByText } = render(AccountPage);
    await settle();

    expect(container.querySelector('table')).not.toBeNull();
    await expect.element(getByText('Email address', { exact: true })).toBeVisible();
    await expect.element(getByRole('row', { name: 'alice@example.com Primary' })).toBeVisible();
    await expect.element(getByRole('button', { name: 'Make primary' })).toBeVisible();
    expect(mocks.listVerifiedEmails).toHaveBeenCalledWith('U123abcetc.');

    await getByRole('button', { name: 'Add email address' }).click();

    await expect.element(getByRole('dialog', { name: 'Add email address' })).toBeInTheDocument();
    await expect
      .element(getByRole('textbox', { name: 'Email address', exact: true }))
      .toBeVisible();
    await expect.element(getByRole('textbox', { name: 'Confirm email address' })).toBeVisible();
    await expect.element(getByText(/six-digit verification code/)).toBeVisible();
  });

  it('does not reuse verified email cache entries for another authenticated user', async () => {
    const aliceEmails = [{ email: 'alice.private@example.com', primary: true }];
    const bobEmails = [{ email: 'bob.private@example.com', primary: true }];
    let resolveBobEmails!: (emails: typeof bobEmails) => void;
    mocks.listVerifiedEmails
      .mockResolvedValueOnce(aliceEmails)
      .mockImplementationOnce(
        () => new Promise<typeof bobEmails>((resolve) => (resolveBobEmails = resolve))
      );

    const aliceView = render(AccountPage);
    await settle();
    await expect.element(aliceView.getByText('alice.private@example.com')).toBeVisible();
    aliceView.unmount();

    server.currentUser.user = {
      ...server.currentUser.user!,
      id: 'U456defetc.',
      login: 'bob',
      displayName: 'Bob'
    };
    const bobView = render(AccountPage);
    await settle();

    expect(bobView.container.textContent).not.toContain('alice.private@example.com');
    resolveBobEmails(bobEmails);
    await vi.waitFor(() =>
      expect(bobView.container.textContent).toContain('bob.private@example.com')
    );
  });

  it('invalidates admin email views after selecting a primary address', async () => {
    const emails = [
      { email: 'alice@example.com', primary: false },
      { email: 'alice.secondary@example.com', primary: true }
    ];
    mocks.listVerifiedEmails.mockResolvedValue([
      { email: 'alice@example.com', primary: true },
      { email: 'alice.secondary@example.com', primary: false }
    ]);
    mocks.setPrimaryEmail.mockResolvedValue(emails);
    const invalidateQueries = vi.spyOn(queryClient, 'invalidateQueries');

    const { getByRole } = render(AccountPage);
    await settle();
    await getByRole('button', { name: 'Make primary' }).click();
    await settle();

    expect(mocks.setPrimaryEmail).toHaveBeenCalledWith(
      'U123abcetc.',
      'alice.secondary@example.com'
    );
    expect(invalidateQueries).toHaveBeenCalledWith({
      queryKey: adminQueryKeys.membersRoot(server.scope)
    });
    expect(invalidateQueries).toHaveBeenCalledWith({
      queryKey: adminQueryKeys.member(server.scope, 'U123abcetc.'),
      exact: true
    });
    expect(mocks.toastSuccess).toHaveBeenCalledOnce();
  });

  it('reconciles a primary change without stale UI effects after navigation starts', async () => {
    const initial = [
      { email: 'alice@example.com', primary: true },
      { email: 'alice.secondary@example.com', primary: false }
    ];
    const changed = [
      { email: 'alice@example.com', primary: false },
      { email: 'alice.secondary@example.com', primary: true }
    ];
    let resolveSelection = (_emails: typeof changed) => {};
    mocks.listVerifiedEmails.mockResolvedValue(initial);
    mocks.setPrimaryEmail.mockImplementation(
      () => new Promise<typeof changed>((resolve) => (resolveSelection = resolve))
    );
    const invalidateQueries = vi.spyOn(queryClient, 'invalidateQueries');

    const { getByRole } = render(AccountPage);
    await settle();
    await getByRole('button', { name: 'Make primary' }).click();
    const navigationGuard = mocks.beforeNavigate.mock.calls.at(-1)?.[0] as (() => void) | undefined;
    navigationGuard?.();
    resolveSelection(changed);
    await settle();

    expect(
      queryClient.getQueryData(settingsQueryKeys.verifiedEmails(server.scope, 'U123abcetc.'))
    ).toEqual(changed);
    expect(invalidateQueries).toHaveBeenCalledWith({
      queryKey: adminQueryKeys.membersRoot(server.scope)
    });
    expect(mocks.toastSuccess).not.toHaveBeenCalled();
  });

  it('requires matching email addresses before requesting verification', async () => {
    const { getByRole } = render(AccountPage);
    await settle();

    await getByRole('button', { name: 'Add email address' }).click();

    const emailInput = getByRole('textbox', { name: 'Email address', exact: true });
    const confirmationInput = getByRole('textbox', { name: 'Confirm email address' });
    const submitButton = getByRole('button', { name: 'Send verification code' });

    await emailInput.fill('alice.new@example.com');
    await confirmationInput.fill('alice.typo@example.com');

    await expect.element(confirmationInput).toHaveAttribute('aria-invalid', 'true');
    await expect.element(getByRole('alert')).toHaveTextContent('Email addresses do not match');
    await expect.element(submitButton).toBeDisabled();
    expect(mocks.requestEmailVerification).not.toHaveBeenCalled();

    await confirmationInput.fill('ALICE.NEW@example.com');
    await expect.element(submitButton).toBeEnabled();
    await submitButton.click();

    // The app language goes with the request, so the email uses it.
    expect(mocks.requestEmailVerification).toHaveBeenCalledWith(
      'U123abcetc.',
      'alice.new@example.com',
      { locale: expect.any(String) }
    );
    expect(mocks.goto).toHaveBeenCalledWith('/chat/-/settings/account/verify-email');
  });

  it('does not navigate when the verification request outlives its server scope', async () => {
    let resolveRequest = () => {};
    mocks.requestEmailVerification.mockImplementation(
      () => new Promise<void>((resolve) => (resolveRequest = resolve))
    );

    const { getByRole } = render(AccountPage);
    await settle();
    await getByRole('button', { name: 'Add email address' }).click();
    await getByRole('textbox', { name: 'Email address', exact: true }).fill(
      'alice.new@example.com'
    );
    await getByRole('textbox', { name: 'Confirm email address' }).fill('alice.new@example.com');
    await getByRole('button', { name: 'Send verification code' }).click();

    expect(mocks.requestEmailVerification).toHaveBeenCalledOnce();
    server.current = false;
    resolveRequest();
    await settle();

    expect(mocks.goto).not.toHaveBeenCalled();
  });

  it('does not navigate after another navigation starts in the same server scope', async () => {
    let resolveRequest = () => {};
    mocks.requestEmailVerification.mockImplementation(
      () => new Promise<void>((resolve) => (resolveRequest = resolve))
    );

    const { getByRole } = render(AccountPage);
    await settle();
    await getByRole('button', { name: 'Add email address' }).click();
    await getByRole('textbox', { name: 'Email address', exact: true }).fill(
      'alice.new@example.com'
    );
    await getByRole('textbox', { name: 'Confirm email address' }).fill('alice.new@example.com');
    await getByRole('button', { name: 'Send verification code' }).click();

    expect(mocks.requestEmailVerification).toHaveBeenCalledOnce();
    const navigationGuard = mocks.beforeNavigate.mock.calls.at(-1)?.[0] as (() => void) | undefined;
    expect(navigationGuard).toBeTypeOf('function');
    navigationGuard?.();
    resolveRequest();
    await settle();

    expect(mocks.goto).not.toHaveBeenCalled();
  });
});
