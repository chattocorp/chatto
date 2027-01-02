import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import ConfirmPage from './+page.svelte';

const mocks = vi.hoisted(() => ({
  startLink: vi.fn(),
  cancel: vi.fn(),
  confirmLink: vi.fn(),
  createAccount: vi.fn(),
  goto: vi.fn()
}));
vi.mock('$lib/render/pageTitle', () => ({ formatPageTitle: () => 'Chatto' }));
vi.mock('$app/paths', () => ({
  resolve: (path: string) => path,
  match: async () => ({ id: '/chat/[serverId]' })
}));
vi.mock('$app/navigation', () => ({ goto: mocks.goto, pushState: vi.fn() }));
vi.mock('$lib/client', async () => (await import('$lib/test-utils/clientMock')).clientMockDefaults);
vi.mock('$lib/auth/originAuthentication', () => ({ completeOriginAuthentication: vi.fn() }));
vi.mock('$lib/api/externalIdentities', () => ({
  ExternalIdentityFlowKind: { CREATE_ACCOUNT: 1, LINK_ACCOUNT: 2 },
  createExternalIdentityFlowAPI: () => ({
    cancel: mocks.cancel,
    confirmLink: mocks.confirmLink,
    createAccount: mocks.createAccount
  }),
  createExternalIdentityAPI: () => ({ startLink: mocks.startLink })
}));

const data = {
  token: 'create-token',
  existingAccount: true,
  loadError: null,
  user: { id: 'account', login: 'existing', displayName: 'Existing User' },
  pending: {
    kind: 1,
    providerId: 'discord-main',
    providerType: 'discord',
    providerLabel: 'Discord',
    loginHint: 'new-user',
    displayNameHint: '',
    verifiedEmail: null,
    boundUserId: null,
    redirectPath: '/chat/room'
  }
};

describe('existing-account provider confirmation', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.cancel.mockResolvedValue(undefined);
    mocks.startLink.mockRejectedValue(new Error('Link start failed'));
  });

  it('preserves the create flow when starting a bound link fails, and allows retry', async () => {
    const { getByRole, getByText } = await render(ConfirmPage, { props: { data: data as never } });
    await expect.element(getByText('@existing', { exact: true })).toBeVisible();
    const button = getByRole('button', { name: 'Link account', exact: true });
    await button.click();
    await expect.element(getByText('Link start failed')).toBeVisible();
    expect(mocks.startLink).toHaveBeenCalledWith({
      providerId: 'discord-main',
      redirectPath: data.pending.redirectPath
    });
    expect(mocks.cancel).not.toHaveBeenCalled();
    expect(mocks.confirmLink).not.toHaveBeenCalled();
    await button.click();
    expect(mocks.startLink).toHaveBeenCalledTimes(2);
  });

  it('returns cancellation to the saved path even when cleanup fails', async () => {
    mocks.cancel.mockRejectedValue(new Error('Network unavailable'));
    const { getByRole } = await render(ConfirmPage, { props: { data: data as never } });
    await getByRole('button', { name: 'Cancel', exact: true }).click();
    expect(mocks.goto).toHaveBeenCalledWith('/chat/room', { replace: true });
    expect(mocks.startLink).not.toHaveBeenCalled();
  });
});

describe('new-account provider confirmation', () => {
  const createData = (chooseUsername: number, chooseDisplayName?: number) => ({
    ...data,
    existingAccount: false,
    user: null,
    pending: {
      ...data.pending,
      providerType: 'atproto',
      providerLabel: 'Internet Handle',
      loginHint: 'alice.example.social',
      avatarUrl: '/assets/remote/avatar/signature?url=https%3A%2F%2Fcdn.example.test%2Falice.png',
      chooseUsername,
      chooseDisplayName
    }
  });

  it('shows a provider-managed username as a disabled field and never sends it', async () => {
    mocks.createAccount.mockResolvedValue({ userId: 'new', login: 'alice.example.social' });
    const { UsernameChoiceAvailability } = await import('@chatto/client/api/actionAvailability');
    const screen = await render(ConfirmPage, {
      props: { data: createData(UsernameChoiceAvailability.PROVIDER_MANAGED) as never }
    });

    await expect.element(screen.getByRole('heading', { name: /^Join / })).toBeVisible();
    await expect
      .element(screen.getByText('Signed in with Internet Handle', { exact: true }))
      .toBeVisible();
    const preview = screen.getByRole('region', { name: 'Profile preview' });
    await expect
      .element(preview.getByRole('img', { name: 'alice.example.social' }))
      .toHaveAttribute(
        'src',
        '/assets/remote/avatar/signature?url=https%3A%2F%2Fcdn.example.test%2Falice.png'
      );
    await expect.element(preview.getByText('@alice.example.social', { exact: true })).toBeVisible();
    const username = screen.getByRole('textbox', { name: 'Username' });
    await expect.element(username).toBeDisabled();
    await expect.element(username).toHaveValue('alice.example.social');
    await expect
      .element(screen.getByText('Your sign-in provider sets this username.', { exact: true }))
      .toBeVisible();
    await expect
      .element(screen.getByLabelText('Display name'))
      .toHaveAttribute('placeholder', 'alice.example.social');
    await expect
      .element(screen.getByRole('link', { name: 'Sign in to existing account' }))
      .toHaveAttribute('href', '/sso/confirm?token=create-token&existing=1');

    await screen.getByRole('button', { name: 'Create account' }).click();
    expect(mocks.createAccount).toHaveBeenCalledWith({
      token: 'create-token',
      login: '',
      displayName: ''
    });
  });

  it('shows a provider-managed display name as a disabled field and never sends it', async () => {
    mocks.createAccount.mockResolvedValue({ userId: 'new', login: 'alice' });
    const { UsernameChoiceAvailability, DisplayNameChoiceAvailability } =
      await import('@chatto/client/api/actionAvailability');
    const managed = createData(
      UsernameChoiceAvailability.ALLOWED,
      DisplayNameChoiceAvailability.PROVIDER_MANAGED
    );
    managed.pending.displayNameHint = 'Alice from Bluesky';
    const screen = await render(ConfirmPage, { props: { data: managed as never } });

    const displayName = screen.getByLabelText('Display name');
    await expect.element(displayName).toBeDisabled();
    await expect.element(displayName).toHaveValue('Alice from Bluesky');
    await expect
      .element(screen.getByText('Your sign-in provider sets this display name.', { exact: true }))
      .toBeVisible();
    await expect.element(screen.getByRole('textbox', { name: 'Username' })).toBeEnabled();

    await screen.getByRole('button', { name: 'Create account' }).click();
    expect(mocks.createAccount).toHaveBeenCalledWith({
      token: 'create-token',
      login: 'alice.example.social',
      displayName: ''
    });
  });

  it('previews the chosen username when a managed provider gives no display name', async () => {
    const fallback = 'a'.repeat(32);
    const longLogin = fallback + '-extra';
    mocks.createAccount.mockResolvedValue({ userId: 'new', login: longLogin });
    const { UsernameChoiceAvailability, DisplayNameChoiceAvailability } =
      await import('@chatto/client/api/actionAvailability');
    const managed = createData(
      UsernameChoiceAvailability.ALLOWED,
      DisplayNameChoiceAvailability.PROVIDER_MANAGED
    );
    managed.pending.displayNameHint = '';
    const screen = await render(ConfirmPage, { props: { data: managed as never } });

    const username = screen.getByRole('textbox', { name: 'Username' });
    await username.fill('renamed');
    const displayName = screen.getByLabelText('Display name');
    await expect.element(displayName).toBeDisabled();
    await expect.element(displayName).toHaveValue('');
    await expect.element(displayName).toHaveAttribute('placeholder', 'renamed');
    const preview = screen.getByRole('region', { name: 'Profile preview' });
    await expect.element(preview.getByText('@renamed', { exact: true })).toBeVisible();

    await username.fill(longLogin);
    await expect.element(displayName).toHaveAttribute('placeholder', fallback);
    await expect.element(preview.getByText(fallback, { exact: true })).toBeVisible();
    await expect.element(preview.getByText(`@${longLogin}`, { exact: true })).toBeVisible();

    await screen.getByRole('button', { name: 'Create account' }).click();
    expect(mocks.createAccount).toHaveBeenCalledWith({
      token: 'create-token',
      login: longLogin,
      displayName: ''
    });
  });

  it('asks for a username when the user chooses it', async () => {
    const { UsernameChoiceAvailability } = await import('@chatto/client/api/actionAvailability');
    const screen = await render(ConfirmPage, {
      props: { data: createData(UsernameChoiceAvailability.ALLOWED) as never }
    });

    const username = screen.getByRole('textbox', { name: 'Username' });
    await expect.element(username).toBeEnabled();
    await expect.element(username).toHaveValue('alice.example.social');

    await username.fill('-alice');
    await expect
      .element(
        screen.getByText(
          'Start and end with a letter or number. Separate blocks with a single dot, underscore or hyphen.'
        )
      )
      .toBeVisible();
    await expect.element(screen.getByRole('button', { name: 'Create account' })).toBeDisabled();

    // The preview follows the form, so the user sees the profile they create.
    const preview = screen.getByRole('region', { name: 'Profile preview' });
    await username.fill('alice');
    await screen.getByLabelText('Display name').fill('Alice Liddell');
    await expect.element(preview.getByText('Alice Liddell', { exact: true })).toBeVisible();
    await expect.element(preview.getByText('@alice', { exact: true })).toBeVisible();
  });
});
