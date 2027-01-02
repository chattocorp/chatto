import type { UserProfileDetails, VerifiedIdentity } from '@chatto/client/api/users';
import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import { TimeFormat } from '@chatto/api-types/api/v1/viewer_pb';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import { queryClient, removeServerQueries } from '$lib/query/client';
import { q } from '$lib/test-utils';
import { getUserStore, resetUserStoresForTests } from '@chatto/client/server/users';
import { userProfileFixture } from '@chatto/client/testing/userProfile';
import { createTestServerScope, type TestServerScope } from '$lib/test-utils/serverScope.svelte';
import RoomSidebarProfile from './RoomSidebarProfile.svelte';

const batchGetUsers = vi.fn();
const getVerifiedIdentities = vi.fn<() => Promise<VerifiedIdentity[]>>();
/** The shared profile-details read, built from the identity mock. */
const getProfileDetails = vi.fn(async (): Promise<UserProfileDetails> => ({
  roles: [],
  createdAt: null,
  verifiedIdentities: await getVerifiedIdentities()
}));
let server: TestServerScope;
/** The shared profile store of the fixture's server session. */
const userStore = () => getUserStore('origin', server.scope.connection.queryScope);

// The store mock also carries the frontend UI state of its server.
vi.mock(
  '$lib/state/servers/serverUi',
  async () => (await import('$lib/test-utils/serverUiMock')).serverUiIsStore
);

vi.mock('@chatto/client/api/users', () => ({ createUserAPI: vi.fn() }));
vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);
vi.mock('$lib/state/userProfiles.svelte', () => ({
  getLiveBotOwnerUserId: (_userId: string, fallback: string | null) => fallback,
  getLiveAvatarUrl: (_userId: string, fallback: string | null) => fallback,
  getLiveAvatarUrlLarge: (_userId: string, fallback: string | null) => fallback,
  isCustomStatusActive: (status: unknown) => !!status,
  getLiveBio: (_userId: string, fallback: string | null) => fallback,
  getLiveDisplayName: (_userId: string, fallback: string) => fallback,
  getLiveLogin: (_userId: string, fallback: string) => fallback,
  getLiveTimezone: (_userId: string, fallback: string | null) => fallback,
  getLiveCustomStatus: () => null
}));
vi.mock('$lib/components/UserAvatar.svelte', async () => ({
  default: (await import('../../../ChatRootTestStub.svelte')).default
}));
vi.mock('$lib/components/UserCustomStatusBadge.svelte', async () => ({
  default: (await import('../../../ChatRootTestStub.svelte')).default
}));
vi.mock('$lib/components/bots/BotOwnerRow.svelte', async () => ({
  default: (await import('../../../ChatRootTestStub.svelte')).default
}));
vi.mock('$lib/components/bots/BotPermissionSummary.svelte', async () => ({
  default: (await import('../../../ChatRootTestStub.svelte')).default
}));

const bot = {
  id: 'bot-1',
  login: 'helper_bot',
  displayName: 'Helper Bot',
  deleted: false,
  isBot: true,
  bot: { ownerUserId: 'viewer-1' },
  avatarUrl: null,
  bio: null,
  timezone: null,
  presenceStatus: PresenceStatus.OFFLINE
};

const user = {
  id: 'user-1',
  login: 'alice',
  displayName: 'Alice Example',
  deleted: false,
  isBot: false,
  avatarUrl: null,
  bio: 'I build chat software.',
  timezone: 'Europe/Berlin',
  presenceStatus: PresenceStatus.OFFLINE
};

let currentRender: Awaited<ReturnType<typeof render>> | null = null;

async function renderProfile(
  props: {
    userId?: string;
    onSendMessage?: (userId: string) => void;
    onMention?: (login: string) => void;
  } = {}
) {
  currentRender = await render(RoomSidebarProfile, { props: { userId: 'user-1', ...props } });
  return currentRender;
}

/** The profile commands, shown as menu entries below the header. */
async function profileCommands(container: HTMLElement): Promise<HTMLElement> {
  const commands = q(container, '[data-testid="profile-commands"]');
  await expect.element(commands).toBeInTheDocument();
  return commands!;
}

describe('RoomSidebarProfile', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    resetUserStoresForTests();
    server = createTestServerScope({
      serverId: 'origin',
      api: { batchGetUsers, getProfileDetails },
      viewer: {
        settings: { timezone: 'Europe/Berlin', timeFormat: TimeFormat.TIME_FORMAT_24_HOUR }
      },
      store: {
        get projection() {
          return { users: userStore() };
        },
        presence: { get: () => undefined },
        mentionRoles: {
          roles: [
            { name: 'admin', displayName: 'Admin' },
            { name: 'moderator', displayName: 'Moderator' }
          ],
          load: async () => true
        }
      }
    });
    getVerifiedIdentities.mockResolvedValue([
      { method: 'atproto', methodLabel: 'AT Protocol', value: 'alice.example' }
    ]);
    batchGetUsers.mockResolvedValue([user]);
    vi.spyOn(Date, 'now').mockReturnValue(Date.parse('2025-04-27T14:30:00Z'));
  });

  afterEach(async () => {
    await currentRender?.unmount();
    currentRender = null;
    vi.restoreAllMocks();
  });

  it('shows the member date and roles in catalogue order', async () => {
    getProfileDetails.mockResolvedValueOnce({
      roles: ['moderator', 'custom', 'admin'],
      createdAt: '2025-03-14T12:00:00Z',
      verifiedIdentities: []
    });
    userStore().set(user.id, userProfileFixture(user));
    const { container } = await renderProfile();

    const roles = page.getByRole('list', { name: 'Roles' });
    await expect.element(roles).toBeVisible();
    expect(
      Array.from(roles.element().querySelectorAll('li')).map((role) => role.textContent?.trim())
    ).toEqual(['Admin', 'Moderator', 'custom']);
    // The date follows the browser's formatting locale.
    expect(q(container, '[data-testid="profile-member-since"]')?.textContent).toMatch(
      /Member since .*2025/
    );
    expect(q(container, '[data-testid="profile-local-time"]')?.textContent).toContain(
      'Same time as you'
    );
  });

  it('shows Open conversation only when the host can open a conversation', async () => {
    userStore().set(user.id, userProfileFixture(user));
    const withoutHost = await renderProfile();
    await expect.element(page.getByRole('heading', { name: 'Alice Example' })).toBeVisible();
    expect(
      page.getByRole('button', { name: 'Open conversation', exact: true }).elements()
    ).toHaveLength(0);
    await withoutHost.unmount();

    const onSendMessage = vi.fn();
    await renderProfile({ onSendMessage });
    await page.getByRole('button', { name: 'Open conversation', exact: true }).click();
    expect(onSendMessage).toHaveBeenCalledWith('user-1');
  });

  it('shows known and unfamiliar verified identities in the profile header', async () => {
    getVerifiedIdentities.mockResolvedValue([
      { method: 'atproto', methodLabel: 'AT Protocol', value: 'alice.example' },
      { method: 'custom-directory', methodLabel: 'Community directory', value: 'Member 123' }
    ]);
    userStore().set(user.id, userProfileFixture(user));
    const { container } = await renderProfile();
    await expect.element(page.getByText('alice.example', { exact: true })).toBeVisible();
    await expect.element(page.getByTitle('Community directory · Member 123')).toBeVisible();
    // The full profile lists them in its identity header.
    expect(
      q(container, '[data-testid="profile-header"] ul[aria-label="Verified identities"]')
    ).not.toBeNull();
  });

  it('omits the identities after an empty lookup', async () => {
    getVerifiedIdentities.mockResolvedValue([]);
    userStore().set(user.id, userProfileFixture(user));
    const { container } = await renderProfile();
    await expect
      .poll(() =>
        queryClient.getQueryData([
          'server',
          'origin',
          'session',
          server.scope.connection.queryScope,
          'user',
          user.id,
          'profile-details'
        ])
      )
      .toEqual({ roles: [], createdAt: null, verifiedIdentities: [] });
    expect(container.textContent).not.toContain('Verified identities');
  });

  it('renders a cached profile while the fresh query is pending', async () => {
    userStore().set(user.id, userProfileFixture(user));
    batchGetUsers.mockReturnValue(new Promise(() => {}));

    const { container } = await renderProfile();

    expect(container.textContent).toContain('Alice Example');
    expect(container.textContent).toContain('@alice');
    expect(container.textContent).toContain('I build chat software.');
    expect(container.textContent).toContain('16:30');
    expect(container.textContent).not.toContain('Loading');
  });

  it('collapses and expands the bio section', async () => {
    userStore().set(user.id, userProfileFixture(user));
    const { container } = await renderProfile();
    await expect.poll(() => q(container, '[data-testid="profile-bio-heading"]')).not.toBeNull();
    const heading = q(container, '[data-testid="profile-bio-heading"]');

    await expect.element(heading).toHaveAttribute('aria-expanded', 'true');
    await expect.poll(() => q(container, '[data-testid="user-bio"]')).not.toBeNull();
    heading?.click();
    await expect.element(heading).toHaveAttribute('aria-expanded', 'false');
    expect(q(container, '[data-testid="user-bio"]')?.closest('[inert]')).not.toBeNull();

    heading?.click();
    await expect.element(heading).toHaveAttribute('aria-expanded', 'true');
    await expect.poll(() => q(container, '[data-testid="user-bio"]')).not.toBeNull();
  });

  it('omits the bio section when no bio is set', async () => {
    userStore().set(user.id, userProfileFixture({ ...user, bio: null }));
    const { container } = await renderProfile();
    expect(q(container, '[data-testid="profile-bio"]')).toBeNull();
  });

  it('shows loading while an uncached profile is loading', async () => {
    batchGetUsers.mockReturnValue(new Promise(() => {}));

    const { container } = await renderProfile();

    expect(q(container, '[data-loading-dots][aria-busy="true"]')).toBeTruthy();
    expect(container.textContent).not.toContain('Loading');
  });

  it('uses the viewer preferred 12-hour time format', async () => {
    userStore().set(user.id, userProfileFixture(user));
    server.currentUser.user!.settings!.timeFormat = TimeFormat.TIME_FORMAT_12_HOUR;

    const { container } = await renderProfile();

    expect(container.textContent).toMatch(/04:30\s*pm/i);
  });

  it('purges the profile read with the server session cache', async () => {
    await renderProfile();
    const profileReads = () =>
      queryClient
        .getQueryCache()
        .findAll()
        .filter((query) => query.queryKey.includes(user.id));
    await vi.waitFor(() => expect(profileReads()[0]?.state.status).toBe('success'));

    removeServerQueries('origin');

    expect(profileReads()).toHaveLength(0);
  });

  it('shows the not-found state when the query returns no user', async () => {
    batchGetUsers.mockResolvedValue([]);

    const { container } = await renderProfile();

    await vi.waitFor(() => {
      expect(q(container, '[data-tone="danger"]') ?? container).toMatchTextContent(
        'User not found'
      );
    });
  });

  it('uses shared profile updates and deletion instead of retained query data', async () => {
    const profiles = userStore();
    profiles.set(user.id, userProfileFixture(user));
    const { container } = await renderProfile();
    profiles.set(user.id, userProfileFixture({ ...user, displayName: 'Updated profile' }));
    await expect.element(container).toMatchTextContent('Updated profile');
    profiles.delete(user.id);
    await expect.element(container).toMatchTextContent('User not found');
    expect(container.textContent).not.toContain('Alice Example');
  });

  it('renders the header as the shared user card', async () => {
    userStore().set(user.id, userProfileFixture(user));
    const { container } = await renderProfile();

    const card = q(container, '[data-testid="profile-user-card"]');
    await expect.element(card).toMatchTextContent('Alice Example');
    await expect.element(card).toMatchTextContent('@alice');
    await expect
      .element(page.getByRole('heading', { level: 2, name: 'Alice Example' }))
      .toBeInTheDocument();
  });

  it('shows the profile commands without a view-profile action', async () => {
    userStore().set(user.id, userProfileFixture(user));
    const onSendMessage = vi.fn();
    const { container } = await renderProfile({ onSendMessage });

    const dialog = await profileCommands(container);

    expect(dialog.textContent).not.toContain('View profile');
    expect(dialog.textContent).not.toContain('Manage bot');
    const sendMessage = Array.from(dialog.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === 'Open conversation'
    );
    sendMessage!.click();
    expect(onSendMessage).toHaveBeenCalledWith('user-1');
  });

  it('lets the bot owner open bot management from the profile commands', async () => {
    userStore().set(bot.id, userProfileFixture(bot));
    const { container } = await renderProfile({ userId: bot.id });

    const dialog = await profileCommands(container);

    const link = dialog.querySelector('[data-testid="manage-bot"]');
    expect(link?.getAttribute('href')).toMatch(/\/manage\/server\/bots\/bot-1$/);
  });

  it('hides bot management from viewers who do not own or manage the bot', async () => {
    const othersBot = { ...bot, bot: { ownerUserId: 'someone-else' } };
    userStore().set(bot.id, userProfileFixture(othersBot));
    const { container } = await renderProfile({ userId: bot.id });

    const dialog = await profileCommands(container);

    expect(dialog.querySelector('[data-testid="manage-bot"]')).toBeNull();
  });
});
