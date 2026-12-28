import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushSync } from 'svelte';
import { Code, ConnectError } from '@connectrpc/connect';
import { render } from 'vitest-browser-svelte';
import { RoomKind } from '@chatto/client/api/roomDirectory';
import { TimeFormat } from '@chatto/api-types/api/v1/viewer_pb';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { setReactiveLocale } from '$lib/i18n/state.svelte';
import { queryClient } from '$lib/query/client';
import { settingsQueryKeys } from '$lib/query/settings';
import { formatDateTime, timeFormatSettingsFor } from '$lib/utils/formatTime';
import { createTestServerScope, type TestServerScope } from '$lib/test-utils/serverScope.svelte';

const mocks = vi.hoisted(() => ({
  beforeNavigate: vi.fn(),
  goto: vi.fn(),
  toastSuccess: vi.fn(),
  toastError: vi.fn(),
  bot: {
    id: 'bot-user-id',
    login: 'helper_bot',
    displayName: 'Helper Bot',
    avatarUrl: null,
    bio: 'Initial bot bio',
    timezone: null,
    ownerUserId: 'owner-user-id',
    deactivated: false,
    createdAt: null,
    lastLoginChange: null as Date | null,
    apiKeys: [
      {
        id: 'legacy',
        name: 'Default key',
        createdAt: new Date('2026-08-21T12:00:00Z'),
        lastUsedState: 'no_use_recorded' as const,
        lastUsedAt: null
      }
    ],
    incomingWebhooks: []
  }
}));

// Page titles are tested separately from this page's partial route/server fixtures.
vi.mock('$lib/render/pageTitle', () => ({ formatPageTitle: () => 'Chatto' }));

vi.mock('$app/navigation', async (importOriginal) => ({
  ...(await importOriginal<typeof import('$app/navigation')>()),
  beforeNavigate: mocks.beforeNavigate,
  goto: mocks.goto
}));

vi.mock('$app/state', () => ({
  page: {
    get params() {
      return { botId: routeBotId };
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

const api = {
  deleteBot: vi.fn(),
  getBot: vi.fn(),
  listOutboundWebhooks: vi.fn(),
  batchGetUsers: vi.fn(),
  listUsers: vi.fn(),
  createApiKey: vi.fn(),
  revokeApiKey: vi.fn(),
  reassignBotOwner: vi.fn(),
  createBotIncomingWebhook: vi.fn(),
  revokeBotIncomingWebhook: vi.fn(),
  updateUserProfile: vi.fn(),
  uploadAvatar: vi.fn(),
  deleteAvatar: vi.fn(),
  getMember: vi.fn(),
  setUserDeactivated: vi.fn()
};
let server: TestServerScope;
let routeBotId = $state('bot-user-id');
let routeId = $state('/chat/[serverId]/manage/server/bots/[botId]');

type Section = 'overview' | 'integrations' | 'permissions';

function renderSection(section: Section) {
  routeId =
    section === 'overview'
      ? '/chat/[serverId]/manage/server/bots/[botId]'
      : `/chat/[serverId]/manage/server/bots/[botId]/${section}`;
  return render(BotDetailTestHarness, { props: { section } });
}

vi.mock('$lib/components/rbac', async () => ({
  UserPermissionsMatrix: (await import('./BotUserPermissionsMatrixMock.svelte')).default
}));

vi.mock('$lib/ui/toast', () => ({
  toast: { success: mocks.toastSuccess, error: mocks.toastError }
}));

import BotDetailTestHarness from './BotDetailTestHarness.svelte';

function setInput(input: HTMLInputElement | HTMLTextAreaElement, value: string): void {
  input.value = value;
  input.dispatchEvent(new Event('input', { bubbles: true }));
  flushSync();
}

function buttonByText(root: ParentNode, text: string): HTMLButtonElement {
  const button = [...root.querySelectorAll('button')].find(
    (candidate) => (candidate.getAttribute('aria-label') || candidate.textContent?.trim()) === text
  );
  if (!(button instanceof HTMLButtonElement)) throw new Error(`Button not found: ${text}`);
  return button;
}

/** Open the dialog of the incoming section, which follows the outbound section. */
function openIncomingWebhookDialog(root: ParentNode): void {
  const buttons = [...root.querySelectorAll('button')].filter(
    (button) => button.textContent?.trim() === 'Create webhook'
  );
  buttons.at(-1)!.click();
}

async function settle(): Promise<void> {
  await vi.waitFor(() => expect(queryClient.isFetching()).toBe(0));
  flushSync();
}

/** After a rename, the server reports the new username and the time of the change on every read. */
function serverRecordsRename(login: string): void {
  api.updateUserProfile.mockImplementationOnce((id: string) => {
    api.getBot.mockResolvedValue({ ...mocks.bot, login, lastLoginChange: new Date() });
    return Promise.resolve({ ...mocks.bot, id, login });
  });
}

describe('Bot detail page', () => {
  beforeEach(async () => {
    queryClient.clear();
    vi.clearAllMocks();
    routeBotId = 'bot-user-id';
    server = createTestServerScope({
      api,
      permissions: { canManageBots: true },
      store: {
        navigation: {
          rooms: [
            { id: 'R-alerts', name: 'alerts', type: RoomKind.CHANNEL },
            { id: 'R-general', name: 'general', type: RoomKind.CHANNEL },
            { id: 'R-dm', name: 'Private conversation', type: RoomKind.DM }
          ]
        }
      }
    });
    Object.assign(server.scope.store.serverInfo, { supportsApiKeys: true });
    mocks.bot.lastLoginChange = null;
    api.updateUserProfile.mockImplementation(
      (userId: string, input: { login?: string; displayName?: string; bio?: string }) =>
        Promise.resolve({
          id: userId,
          login: input.login ?? mocks.bot.login,
          displayName: input.displayName ?? mocks.bot.displayName,
          bio: input.bio ?? mocks.bot.bio,
          deleted: false,
          avatarUrl: null
        })
    );
    api.listOutboundWebhooks.mockResolvedValue([]);
    api.getBot.mockResolvedValue(mocks.bot);
    api.batchGetUsers.mockResolvedValue([]);
    api.listUsers.mockResolvedValue({ members: [], totalCount: 0, hasMore: false });
    api.reassignBotOwner.mockImplementation((botId: string, ownerUserId: string) =>
      Promise.resolve({ ...mocks.bot, id: botId, ownerUserId })
    );
    api.createApiKey.mockResolvedValue('created-secret');
    api.revokeApiKey.mockResolvedValue(undefined);
    api.createBotIncomingWebhook.mockResolvedValue({
      bot: {
        ...mocks.bot,
        incomingWebhooks: [
          {
            id: 'webhook-id',
            name: 'Production',
            createdAt: new Date(),
            lastUsedState: 'no_use_recorded' as const,
            lastUsedAt: null
          }
        ]
      },
      webhookUrl: 'https://chat.example/webhooks/incoming/secret'
    });
    api.revokeBotIncomingWebhook.mockResolvedValue({ ...mocks.bot, incomingWebhooks: [] });
    api.uploadAvatar.mockResolvedValue({ id: mocks.bot.id, avatarUrl: '/bot-avatar.webp' });
    api.deleteAvatar.mockResolvedValue({ id: mocks.bot.id, avatarUrl: null });
    await loadLocaleMessages('en-GB');
    setReactiveLocale('en-GB');
  });

  it('tells when the bot is deactivated', async () => {
    api.getBot.mockResolvedValue({ ...mocks.bot, deactivated: true });
    const rendered = renderSection('overview');
    await expect
      .element(rendered.getByText('This bot is deactivated.', { exact: false }))
      .toBeVisible();
  });

  it('shows no deactivation notice for an active bot', async () => {
    const rendered = renderSection('overview');
    await expect.element(rendered.getByText('Helper Bot').first()).toBeVisible();
    expect(rendered.container.textContent).not.toContain('This bot is deactivated.');
  });

  it('lets an account manager deactivate and reactivate the bot', async () => {
    server.permissions.canAdminViewUsers = true;
    server.permissions.canAdminManageAccounts = true;
    api.getMember.mockResolvedValue({
      member: { id: 'bot-user-id', viewerCanChangeDeactivation: true }
    });
    api.setUserDeactivated.mockImplementation(() => {
      // The server now reports the new state on every read.
      api.getBot.mockResolvedValue({ ...mocks.bot, deactivated: true });
      return Promise.resolve({
        id: 'bot-user-id',
        deactivated: true,
        viewerCanChangeDeactivation: true
      });
    });
    const rendered = renderSection('overview');
    await rendered.getByRole('button', { name: 'Deactivate account', exact: true }).click();
    expect(api.setUserDeactivated).not.toHaveBeenCalled();
    const dialog = rendered.getByRole('dialog');
    await expect.element(dialog).toHaveTextContent('incoming webhooks will stop working');
    await dialog.getByRole('button', { name: 'Deactivate account', exact: true }).click();
    await vi.waitFor(() =>
      expect(api.setUserDeactivated).toHaveBeenCalledWith('bot-user-id', true)
    );
    await expect
      .element(rendered.getByRole('button', { name: 'Reactivate account', exact: true }))
      .toBeVisible();
    await expect
      .element(rendered.getByText('This bot is deactivated.', { exact: false }))
      .toBeVisible();
  });

  it('hides deactivation when the server does not authorize it', async () => {
    server.permissions.canAdminViewUsers = true;
    server.permissions.canAdminManageAccounts = true;
    api.getMember.mockResolvedValue({
      member: { id: 'bot-user-id', viewerCanChangeDeactivation: false }
    });
    const rendered = renderSection('overview');
    await vi.waitFor(() => expect(api.getMember).toHaveBeenCalled());
    await expect.element(rendered.getByText('Helper Bot').first()).toBeVisible();
    expect(rendered.container.textContent).not.toContain('Deactivate account');
  });

  it('does not read the admin member without account-management permissions', async () => {
    const rendered = renderSection('overview');
    await expect.element(rendered.getByText('Helper Bot').first()).toBeVisible();
    expect(api.getMember).not.toHaveBeenCalled();
    expect(rendered.container.textContent).not.toContain('Deactivate account');
  });

  it('shows outbound webhook settings', async () => {
    const { container } = renderSection('integrations');
    await settle();
    expect(container.querySelector('[data-testid="bot-outbound-webhooks"]')).not.toBeNull();
    expect(api.listOutboundWebhooks).toHaveBeenCalledTimes(1);
  });

  it('creates a named incoming webhook and shows its URL once', async () => {
    const { container } = renderSection('integrations');
    await settle();

    openIncomingWebhookDialog(container);
    flushSync();
    setInput(container.querySelector('#create-bot-webhook-name') as HTMLInputElement, 'Production');
    const createButtons = [...container.querySelectorAll('button')].filter(
      (button) => button.textContent?.trim() === 'Create webhook'
    );
    createButtons.at(-1)?.click();
    await vi.waitFor(() =>
      expect(api.createBotIncomingWebhook).toHaveBeenCalledWith('bot-user-id', 'Production')
    );
    await vi.waitFor(() =>
      expect(container.textContent).toContain('https://chat.example/webhooks/incoming/secret')
    );
    expect(container.textContent).toContain('This URL is shown only once');
  });

  it('includes the selected room in the show-once URL and resets it for the next webhook', async () => {
    api.createBotIncomingWebhook.mockResolvedValue({
      webhookUrl: 'https://chat.example/webhooks/incoming/secret?existing=keep'
    });
    const { container } = renderSection('integrations');
    await settle();

    openIncomingWebhookDialog(container);
    flushSync();
    const select = container.querySelector('#create-bot-webhook-room') as HTMLSelectElement;
    expect([...select.options].map((option) => option.value)).toEqual([
      '',
      'R-alerts',
      'R-general'
    ]);
    select.value = 'R-alerts';
    select.dispatchEvent(new Event('change', { bubbles: true }));
    flushSync();
    setInput(container.querySelector('#create-bot-webhook-name') as HTMLInputElement, 'Grafana');
    buttonByText(container.querySelector('dialog[open]')!, 'Create webhook').click();

    await vi.waitFor(() =>
      expect(container.querySelector('dialog[open] code')?.textContent).toBe(
        'https://chat.example/webhooks/incoming/secret?existing=keep&room_id=R-alerts'
      )
    );
    expect(api.createBotIncomingWebhook).toHaveBeenCalledWith('bot-user-id', 'Grafana');
    buttonByText(container, 'Got it').click();
    flushSync();
    expect(container.textContent).not.toContain('/incoming/secret');
    openIncomingWebhookDialog(container);
    flushSync();
    expect((container.querySelector('#create-bot-webhook-room') as HTMLSelectElement).value).toBe(
      ''
    );
  });

  it('saves only the changed bot profile fields and caches the result', async () => {
    const { container } = renderSection('overview');
    await settle();

    setInput(
      container.querySelector('[data-testid="bot-profile-display-name"]') as HTMLInputElement,
      'Renamed Bot'
    );
    buttonByText(container, 'Save changes').click();

    await vi.waitFor(() =>
      expect(api.updateUserProfile).toHaveBeenCalledWith('bot-user-id', {
        displayName: 'Renamed Bot'
      })
    );
    await vi.waitFor(() => {
      const cached = queryClient.getQueryData<{ displayName: string; bio: string | null }>(
        settingsQueryKeys.bot(server.scope, 'bot-user-id')
      );
      expect(cached?.displayName).toBe('Renamed Bot');
      expect(cached?.bio).toBe('Initial bot bio');
    });
    expect(mocks.toastSuccess).toHaveBeenCalledWith('Bot profile updated');
  });

  it('keeps the bot profile draft when a save fails', async () => {
    api.updateUserProfile.mockRejectedValueOnce(new Error('Username is already taken'));
    const { container } = renderSection('overview');
    await settle();

    const login = container.querySelector('[data-testid="bot-profile-login"]') as HTMLInputElement;
    setInput(login, 'taken_login');
    buttonByText(container, 'Save changes').click();
    await vi.waitFor(() => buttonByText(document, 'Change username').click());

    await vi.waitFor(() => expect(container.textContent).toContain('Username is already taken'));
    expect(login.value).toBe('taken_login');
  });

  it('does not send back an untouched field that changed during the edit', async () => {
    const { container } = renderSection('overview');
    await settle();

    setInput(
      container.querySelector('[data-testid="bot-profile-login"]') as HTMLInputElement,
      'renamed_bot'
    );
    // A realtime refresh delivers another manager's display-name change.
    queryClient.setQueryData(settingsQueryKeys.bot(server.scope, 'bot-user-id'), {
      ...mocks.bot,
      displayName: 'Renamed Elsewhere'
    });
    flushSync();
    await vi.waitFor(() => expect(container.textContent).toContain('Renamed Elsewhere'));
    buttonByText(container, 'Save changes').click();
    await vi.waitFor(() => buttonByText(document, 'Change username').click());

    await vi.waitFor(() =>
      expect(api.updateUserProfile).toHaveBeenCalledWith('bot-user-id', {
        login: 'renamed_bot'
      })
    );
  });

  it('shows a localized message when the profile changed concurrently', async () => {
    api.updateUserProfile.mockRejectedValueOnce(
      new ConnectError('optimistic concurrency sequence mismatch', Code.Aborted)
    );
    const { container } = renderSection('overview');
    await settle();

    setInput(
      container.querySelector('[data-testid="bot-profile-display-name"]') as HTMLInputElement,
      'Conflicting Name'
    );
    buttonByText(container, 'Save changes').click();

    await vi.waitFor(() =>
      expect(container.textContent).toContain('This profile changed while you were editing it.')
    );
    expect(container.textContent).not.toContain('optimistic concurrency');
  });

  it('confirms a username change and then locks the username during the cooldown', async () => {
    serverRecordsRename('fresh_name');
    const { container } = renderSection('overview');
    await settle();

    const login = container.querySelector('[data-testid="bot-profile-login"]') as HTMLInputElement;
    setInput(login, 'fresh_name');
    buttonByText(container, 'Save changes').click();
    await vi.waitFor(() =>
      expect(document.body.textContent).toContain('Change the username of this bot to @fresh_name?')
    );
    expect(api.updateUserProfile).not.toHaveBeenCalled();

    buttonByText(document, 'Change username').click();
    await vi.waitFor(() =>
      expect(api.updateUserProfile).toHaveBeenCalledWith('bot-user-id', { login: 'fresh_name' })
    );
    await vi.waitFor(() =>
      expect(container.querySelector('[data-testid="bot-profile-login-cooldown"]')).not.toBeNull()
    );
    expect(login.disabled).toBe(true);
  });

  it('saves a case-only rename without confirmation or a cooldown lock', async () => {
    const { container } = renderSection('overview');
    await settle();

    const login = container.querySelector('[data-testid="bot-profile-login"]') as HTMLInputElement;
    setInput(login, 'Helper_Bot');
    buttonByText(container, 'Save changes').click();

    await vi.waitFor(() =>
      expect(api.updateUserProfile).toHaveBeenCalledWith('bot-user-id', { login: 'Helper_Bot' })
    );
    expect(document.body.textContent).not.toContain('Change the username of this bot');
    await vi.waitFor(() => expect(mocks.toastSuccess).toHaveBeenCalled());
    expect(login.disabled).toBe(false);
    expect(container.querySelector('[data-testid="bot-profile-login-cooldown"]')).toBeNull();
  });

  it('keeps the started cooldown in the bot cache after a rename', async () => {
    serverRecordsRename('fresh_name');
    const { container } = renderSection('overview');
    await settle();

    setInput(
      container.querySelector('[data-testid="bot-profile-login"]') as HTMLInputElement,
      'fresh_name'
    );
    buttonByText(container, 'Save changes').click();
    await vi.waitFor(() => buttonByText(document, 'Change username').click());

    await vi.waitFor(() => {
      const cached = queryClient.getQueryData<{ lastLoginChange: Date | null }>(
        settingsQueryKeys.bot(server.scope, 'bot-user-id')
      );
      expect(cached?.lastLoginChange).toBeInstanceOf(Date);
    });
  });

  it('explains why a username edit cannot be saved when a cooldown starts during the edit', async () => {
    const { container } = renderSection('overview');
    await settle();

    setInput(
      container.querySelector('[data-testid="bot-profile-login"]') as HTMLInputElement,
      'late_rename'
    );
    // Another manager's rename arrives while this form is open.
    queryClient.setQueryData(settingsQueryKeys.bot(server.scope, 'bot-user-id'), {
      ...mocks.bot,
      lastLoginChange: new Date()
    });
    flushSync();
    await vi.waitFor(() =>
      expect(container.querySelector('[data-testid="bot-profile-login-cooldown"]')).not.toBeNull()
    );
    buttonByText(container, 'Save changes').click();

    await vi.waitFor(() =>
      expect(container.querySelector('[role="alert"]')?.textContent).toContain(
        'The username of this bot can change again in'
      )
    );
    expect(api.updateUserProfile).not.toHaveBeenCalled();
  });

  it('keeps the draft when the username confirmation is cancelled', async () => {
    const { container } = renderSection('overview');
    await settle();
    const login = container.querySelector('[data-testid="bot-profile-login"]') as HTMLInputElement;
    setInput(login, 'renamed_bot');
    buttonByText(container, 'Save changes').click();
    await vi.waitFor(() => expect(container.querySelector('dialog[open]')).not.toBeNull());
    buttonByText(container.querySelector('dialog[open]')!, 'Cancel').click();
    await vi.waitFor(() => expect(login.disabled).toBe(false));
    expect(login.value).toBe('renamed_bot');
    expect(buttonByText(container, 'Save changes').disabled).toBe(false);
    expect(api.updateUserProfile).not.toHaveBeenCalled();
  });

  it('discards profile edits and warns before leaving only while there are edits', async () => {
    const { container } = renderSection('overview');
    await settle();
    const name = container.querySelector('#bot-profile-display-name') as HTMLInputElement;
    const discard = buttonByText(container, 'Discard changes');
    const navigate = mocks.beforeNavigate.mock.calls.at(-1)![0];
    const cancel = vi.fn();
    expect(discard.disabled).toBe(true);
    setInput(name, 'Renamed Bot');
    navigate({ type: 'leave', cancel });
    expect(cancel).toHaveBeenCalledOnce();

    discard.click();
    flushSync();
    expect(name.value).toBe('Helper Bot');
    navigate({ type: 'leave', cancel });
    expect(cancel).toHaveBeenCalledOnce();
    expect(api.updateUserProfile).not.toHaveBeenCalled();
  });

  it('does not let unsaved edits stop the navigation after a bot deletion', async () => {
    api.deleteBot.mockResolvedValue(undefined);
    const cancel = vi.fn();
    const { container } = renderSection('overview');
    await settle();
    setInput(container.querySelector('#bot-profile-display-name') as HTMLInputElement, 'Renamed');
    const navigate = mocks.beforeNavigate.mock.calls.at(-1)![0];
    mocks.goto.mockImplementationOnce(async () => navigate({ type: 'goto', cancel }));
    buttonByText(container, 'Delete').click();
    flushSync();
    buttonByText(container.querySelector('dialog[open]')!, 'Delete bot').click();
    await vi.waitFor(() => expect(mocks.goto).toHaveBeenCalledOnce());
    expect(cancel).not.toHaveBeenCalled();
  });

  it('uses bot-specific help text for the bio', async () => {
    const { container } = renderSection('overview');
    await settle();

    expect(container.textContent).toContain('shown on the profile of the bot.');
    expect(container.textContent).not.toContain('shown on your profile');
  });

  it('locks the username while the bot cooldown is active', async () => {
    mocks.bot.lastLoginChange = new Date();
    const { container } = renderSection('overview');
    await settle();

    const login = container.querySelector('[data-testid="bot-profile-login"]') as HTMLInputElement;
    expect(login.disabled).toBe(true);
    expect(
      container.querySelector('[data-testid="bot-profile-login-cooldown"]')?.textContent
    ).toContain('The username of this bot can change again in');
  });

  it('lets an account manager rename a bot during its cooldown without confirmation', async () => {
    server.permissions.canManageBots = false;
    server.permissions.canAdminManageAccounts = true;
    mocks.bot.lastLoginChange = new Date();
    const { container } = renderSection('overview');
    await settle();

    const login = container.querySelector('[data-testid="bot-profile-login"]') as HTMLInputElement;
    expect(login.disabled).toBe(false);
    setInput(login, 'admin_renamed');
    buttonByText(container, 'Save changes').click();

    await vi.waitFor(() =>
      expect(api.updateUserProfile).toHaveBeenCalledWith('bot-user-id', {
        login: 'admin_renamed'
      })
    );
    expect(document.body.textContent).not.toContain('Change the username of this bot');
  });

  it('hides bot profile editing from viewers who cannot manage the bot', async () => {
    server.permissions.canManageBots = false;
    const { container } = renderSection('overview');
    await settle();

    expect(container.querySelector('[data-testid="bot-profile-login"]')).toBeNull();
  });

  it('uploads the selected bot avatar through the user API', async () => {
    const { container } = renderSection('overview');
    await settle();
    const file = new File([new Uint8Array([137, 80, 78, 71])], 'bot.png', {
      type: 'image/png'
    });
    const input = container.querySelector('input[type="file"]') as HTMLInputElement;
    Object.defineProperty(input, 'files', { configurable: true, value: [file] });
    input.dispatchEvent(new Event('change', { bubbles: true }));

    await vi.waitFor(() => expect(api.uploadAvatar).toHaveBeenCalledWith('bot-user-id', file));
    await vi.waitFor(() => {
      const cached = queryClient.getQueryData<{ avatarUrl: string | null }>(
        settingsQueryKeys.bot(server.scope, 'bot-user-id')
      );
      expect(cached?.avatarUrl).toBe('/bot-avatar.webp');
    });
  });

  it('creates and revokes API keys independently', async () => {
    const { container } = renderSection('integrations');
    await settle();

    buttonByText(container, 'Create API key').click();
    flushSync();
    setInput(container.querySelector('#create-bot-api-key-name') as HTMLInputElement, 'Production');
    const createButtons = [...container.querySelectorAll('button')].filter(
      (button) => button.textContent?.trim() === 'Create API key'
    );
    createButtons.at(-1)?.click();
    await vi.waitFor(() =>
      expect(api.createApiKey).toHaveBeenCalledWith({
        botUserId: 'bot-user-id',
        name: 'Production'
      })
    );
    await vi.waitFor(() => expect(container.textContent).toContain('created-secret'));

    buttonByText(container, 'Revoke key').click();
    flushSync();
    const revokeButtons = [...document.querySelectorAll('button')].filter(
      (button) => button.textContent?.trim() === 'Revoke key'
    );
    revokeButtons.at(-1)?.click();
    await vi.waitFor(() =>
      expect(api.revokeApiKey).toHaveBeenCalledWith({ botUserId: 'bot-user-id' }, 'legacy')
    );
  });

  it.each(['0.7.0-beta.0', undefined])(
    'keeps keys read-only until advertised (upgrade target %s)',
    async (apiKeyUpgradeVersion) => {
      Object.assign(server.scope.store.serverInfo, {
        supportsApiKeys: false,
        apiKeyUpgradeVersion
      });
      const { container } = renderSection('integrations');
      await settle();
      const keys = container.querySelector('[data-testid="bot-api-keys"]');
      expect(keys?.textContent).toContain(mocks.bot.apiKeys[0].name);
      expect(keys?.querySelector('button')).toBeNull();
      expect(container.textContent).not.toContain('Create API key');
      expect(container.textContent.includes('0.7.0-beta.0')).toBe(Boolean(apiKeyUpgradeVersion));
    }
  );

  it('closes a pending credential revocation when the route reuses the page for another bot', async () => {
    api.getBot.mockImplementation((botId: string) => Promise.resolve({ ...mocks.bot, id: botId }));
    const { container } = renderSection('integrations');
    await settle();

    buttonByText(container, 'Revoke key').click();
    flushSync();
    expect(container.querySelector('dialog[open]')).not.toBeNull();

    queryClient.setQueryData(settingsQueryKeys.bot(server.scope, 'bot-b'), {
      ...mocks.bot,
      id: 'bot-b'
    });
    routeBotId = 'bot-b';
    await vi.waitFor(() =>
      expect(container.querySelector('a[aria-current="page"]')?.getAttribute('href')).toContain(
        'bot-b'
      )
    );
    await settle();

    expect(container.querySelector('dialog[open]')).toBeNull();
    expect(api.revokeApiKey).not.toHaveBeenCalled();
  });

  it('keeps hydrated webhook telemetry while it refetches after credential issuance', async () => {
    const recordedAt = new Date('2026-08-27T12:30:00Z');
    const hydrated = {
      ...mocks.bot,
      incomingWebhooks: [
        {
          id: 'existing-webhook',
          name: 'Monitoring',
          createdAt: new Date('2026-08-27T11:00:00Z'),
          lastUsedState: 'recorded' as const,
          lastUsedAt: recordedAt
        }
      ]
    };
    api.getBot.mockResolvedValueOnce(hydrated).mockImplementation(() => new Promise(() => {}));
    api.createBotIncomingWebhook.mockResolvedValue({
      bot: {
        ...hydrated,
        incomingWebhooks: [
          { ...hydrated.incomingWebhooks[0], lastUsedState: 'unavailable', lastUsedAt: null },
          {
            id: 'new-webhook',
            name: 'Production',
            createdAt: new Date(),
            lastUsedState: 'no_use_recorded',
            lastUsedAt: null
          }
        ]
      },
      webhookUrl: 'https://chat.example/webhooks/incoming/secret'
    });
    const { container } = renderSection('integrations');
    await settle();

    openIncomingWebhookDialog(container);
    flushSync();
    setInput(container.querySelector('#create-bot-webhook-name') as HTMLInputElement, 'Production');
    const createButtons = [...container.querySelectorAll('button')].filter(
      (button) => button.textContent?.trim() === 'Create webhook'
    );
    createButtons.at(-1)?.click();
    await vi.waitFor(() => expect(api.getBot).toHaveBeenCalledTimes(2));

    const cached = queryClient.getQueryData<typeof hydrated>(
      settingsQueryKeys.bot(server.scope, 'bot-user-id')
    );
    expect(cached?.incomingWebhooks[0]).toMatchObject({
      id: 'existing-webhook',
      lastUsedState: 'recorded',
      lastUsedAt: recordedAt
    });
  });

  it('shows independent webhook lifecycle and last-use states', async () => {
    const recordedAt = new Date('2026-08-27T12:30:00Z');
    api.getBot.mockResolvedValue({
      ...mocks.bot,
      incomingWebhooks: [
        {
          id: 'first',
          name: 'Production',
          createdAt: new Date('2026-08-27T10:00:00Z'),
          lastUsedState: 'no_use_recorded',
          lastUsedAt: null
        },
        {
          id: 'second',
          name: 'Monitoring',
          createdAt: new Date('2026-08-27T11:00:00Z'),
          lastUsedState: 'recorded',
          lastUsedAt: recordedAt
        },
        {
          id: 'third',
          name: 'Unavailable',
          createdAt: new Date('2026-08-27T12:00:00Z'),
          lastUsedState: 'unavailable',
          lastUsedAt: null
        }
      ]
    });
    const { container } = renderSection('integrations');
    await settle();

    expect(container.textContent).toContain('Production');
    expect(container.textContent).toContain('Monitoring');
    expect(container.textContent).toContain('No use recorded');
    expect(container.textContent).toContain('Temporarily unavailable');
    expect(container.textContent).toContain(
      formatDateTime(recordedAt, timeFormatSettingsFor(null), 'en-GB')
    );
  });

  it('shows the bot user ID and hydrates its owner as a reusable user identity', async () => {
    api.batchGetUsers.mockResolvedValue([
      {
        id: 'owner-user-id',
        login: 'alice',
        displayName: 'Alice Owner',
        avatarUrl: null,
        deleted: false,
        isBot: false
      }
    ]);
    const { container } = renderSection('overview');
    await vi.waitFor(() => {
      expect(container.textContent).toContain('Alice Owner');
    });

    expect(api.batchGetUsers).toHaveBeenCalledWith(['owner-user-id']);
    expect(container.textContent).toContain('User ID');
    expect(container.textContent).toContain('bot-user-id');
    expect(container.querySelector('button[title="Copy to clipboard"]')).not.toBeNull();
    expect(container.textContent).toContain('Owner');
    expect(container.textContent).toContain('Alice Owner');
    expect(container.textContent).not.toContain('owner-user-id');
    expect(container.querySelector('[data-testid="user-identity"]')).not.toBeNull();
  });

  it("formats API key timestamps with the viewer's timezone and time format", async () => {
    const settings = { timezone: 'America/New_York', timeFormat: TimeFormat.TIME_FORMAT_24_HOUR };
    server.currentUser.user!.settings = settings;
    const { container } = renderSection('integrations');
    await settle();

    const expected = formatDateTime(
      mocks.bot.apiKeys[0].createdAt,
      timeFormatSettingsFor(settings),
      'en-GB'
    );
    expect(container.querySelector('[data-testid="bot-api-keys"]')?.textContent).toContain(
      expected
    );
  });

  it('shows owner reassignment only to bot managers', async () => {
    server.permissions.canManageBots = false;
    const { container } = renderSection('overview');
    await settle();

    expect(container.textContent).not.toContain('Reassign owner');
  });

  it('shows only identity management to an account manager who does not manage bots', async () => {
    server.permissions.canManageBots = false;
    server.permissions.canAdminManageAccounts = true;
    const { container } = renderSection('overview');
    await settle();

    expect(container.textContent).toContain('Upload avatar');
    expect(container.querySelector('[data-testid="bot-profile-login"]')).not.toBeNull();
    expect(container.textContent).not.toContain('Reassign owner');
    // Only the Overview section is available, so the section tabs are hidden.
    expect(container.querySelector('nav[aria-label="Bot sections"]')).toBeNull();
  });

  it('offers every section to a bot manager and marks the current one', async () => {
    const { container } = renderSection('integrations');
    await settle();

    const nav = container.querySelector('nav[aria-label="Bot sections"]');
    const links = [...(nav?.querySelectorAll('a') ?? [])].map((link) => ({
      label: link.textContent?.trim(),
      href: link.getAttribute('href'),
      current: link.getAttribute('aria-current')
    }));
    expect(links).toEqual([
      { label: 'Overview', href: '/chat/-/manage/server/bots/bot-user-id', current: null },
      {
        label: 'Integrations',
        href: '/chat/-/manage/server/bots/bot-user-id/integrations',
        current: 'page'
      },
      {
        label: 'Permissions',
        href: '/chat/-/manage/server/bots/bot-user-id/permissions',
        current: null
      }
    ]);
  });

  it('denies the integrations section to a viewer who cannot operate the bot', async () => {
    server.permissions.canManageBots = false;
    server.permissions.canAdminManageAccounts = true;
    const { container } = renderSection('integrations');
    await settle();

    expect(container.textContent).toContain('You do not have permission to access this page.');
    expect(container.textContent).not.toContain('Create API key');
    expect(api.listOutboundWebhooks).not.toHaveBeenCalled();
  });

  it('shows the permissions matrix in the permissions section', async () => {
    const { container } = renderSection('permissions');
    await settle();

    expect(container.querySelector('[data-testid="bot-permissions-matrix"]')).not.toBeNull();
  });

  it('denies the permissions section to a viewer who cannot operate the bot', async () => {
    server.permissions.canManageBots = false;
    const { container } = renderSection('permissions');
    await settle();

    expect(container.querySelector('[data-testid="bot-permissions-matrix"]')).toBeNull();
    expect(container.textContent).toContain('You do not have permission to access this page.');
  });

  it('reassigns the bot to a selected human owner', async () => {
    api.listUsers.mockResolvedValue({
      members: [
        {
          id: 'recipient-user-id',
          login: 'recipient',
          displayName: 'Recipient User',
          deleted: false,
          isBot: false,
          avatarUrl: null,
          presenceStatus: 'OFFLINE',
          customStatus: null,
          roles: [],
          createdAt: null
        }
      ],
      totalCount: 1,
      hasMore: false
    });
    const rendered = renderSection('overview');
    await settle();

    buttonByText(rendered.container, 'Reassign owner').click();
    flushSync();
    setInput(document.querySelector('#reassign-bot-owner') as HTMLInputElement, 'recipient');
    await new Promise((resolve) => setTimeout(resolve, 250));
    await vi.waitFor(() => expect(document.body.textContent).toContain('Recipient User'));
    const recipientOption = document.querySelector('button[role="option"]');
    if (!(recipientOption instanceof HTMLButtonElement)) throw new Error('Recipient not found');
    recipientOption.click();
    flushSync();
    const submit = [...document.querySelectorAll('button')]
      .filter((button) => button.textContent?.trim() === 'Reassign owner')
      .at(-1);
    if (!(submit instanceof HTMLButtonElement)) throw new Error('Reassign submit not found');
    submit.click();

    await vi.waitFor(() =>
      expect(api.reassignBotOwner).toHaveBeenCalledWith('bot-user-id', 'recipient-user-id')
    );
    expect(mocks.toastSuccess).toHaveBeenCalledWith('Bot owner reassigned');
  });
});
