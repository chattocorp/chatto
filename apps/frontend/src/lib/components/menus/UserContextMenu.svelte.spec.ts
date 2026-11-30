import type { UserProfileDetails, VerifiedIdentity } from '@chatto/client/api/users';
import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import { RoomKind } from '@chatto/api-types/api/v1/rooms_pb';
import { TimeFormat } from '@chatto/api-types/api/v1/viewer_pb';
import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';

import { q } from '$lib/test-utils';
import { getToasts, toast } from '$lib/ui/toast';
import UserContextMenu from './UserContextMenu.svelte';

/** Profile details without roles or account age, carrying the given identities. */
function details(verifiedIdentities: VerifiedIdentity[]): UserProfileDetails {
  return { roles: [], createdAt: null, verifiedIdentities };
}

const liveProfileState = { bio: null as string | null, timezone: null as string | null };
const viewerSettingsState = {
  timezone: 'Europe/Berlin',
  timeFormat: TimeFormat.TIME_FORMAT_24_HOUR
};
const serverScopeMock = vi.hoisted(() => ({
  serverId: 'server-1',
  getProfileDetails: vi.fn<() => Promise<UserProfileDetails>>(),
  messageSearch: { search: vi.fn(async () => {}) },
  permissions: {
    loaded: true,
    canAdminViewUsers: false,
    canAdminManageAccounts: false,
    canManageBots: false,
    canStartDMs: true
  },
  accountId: 'viewer-1',
  currentUser: { user: { id: 'viewer-1' } },
  projection: { rooms: new Map() }
}));

// The store mock also carries the frontend UI state of its server.
vi.mock(
  '$lib/state/server/serverUi',
  async () => (await import('$lib/test-utils/serverUiMock')).serverUiIsStore
);

const gotoMock = vi.hoisted(() => vi.fn());
vi.mock('$app/navigation', async (importOriginal) => ({
  ...(await importOriginal<typeof import('$app/navigation')>()),
  goto: gotoMock
}));

vi.mock('$lib/navigation', () => ({
  segmentToServerId: vi.fn(),
  serverIdToSegment: (serverId: string) => `${serverId}.example.test`
}));

vi.mock('$lib/state/server/scope.svelte', () => ({
  useServerScope: () => ({
    serverId: serverScopeMock.serverId,
    connection: {
      queryScope: 'menu-session',
      getAPI: () => ({ getProfileDetails: serverScopeMock.getProfileDetails })
    },
    store: {
      get accountId() {
        return serverScopeMock.accountId;
      },
      permissions: serverScopeMock.permissions,
      currentUser: serverScopeMock.currentUser,
      projection: serverScopeMock.projection,
      presence: new Map(),
      mentionRoles: { roles: [], load: async () => true },
      messageSearch: serverScopeMock.messageSearch
    }
  })
}));

vi.mock('$lib/state/userProfiles.svelte', () => ({
  getLiveBio: (_userId: string, fallback: string | null) => liveProfileState.bio ?? fallback,
  getLiveTimezone: (_userId: string, fallback: string | null) =>
    liveProfileState.timezone ?? fallback,
  getLiveDisplayName: (_userId: string, fallback: string) => fallback,
  getLiveLogin: (_userId: string, fallback: string) => fallback,
  getLiveAvatarUrl: (_userId: string, fallback: string | null) => fallback,
  getLiveCustomStatus: (_userId: string, fallback: unknown) => fallback,
  getLiveBotOwnerUserId: (_userId: string, fallback: string | null) => fallback
}));

const user = {
  id: 'user-1',
  login: 'alice',
  displayName: 'Alice Example',
  avatarUrl: null,
  presenceStatus: PresenceStatus.ONLINE,
  customStatus: null
};

let originalShowPopover: typeof HTMLElement.prototype.showPopover;
const writeClipboardText = vi.fn();

function buttonWithText(container: HTMLElement, text: string): HTMLButtonElement | null {
  return (
    Array.from(container.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === text
    ) ?? null
  );
}

function linkWithText(container: HTMLElement, text: string): HTMLAnchorElement | null {
  return (
    Array.from(container.querySelectorAll('a')).find((link) => link.textContent?.trim() === text) ??
    null
  );
}

function renderMenu(props: Record<string, unknown> = {}) {
  return render(UserContextMenu, {
    props: {
      user,
      anchorRect: { top: 10, bottom: 30, left: 20 },
      viewerSettings: viewerSettingsState,
      onClose: vi.fn(),
      ...props
    }
  });
}

beforeAll(() => {
  originalShowPopover = HTMLElement.prototype.showPopover;
  HTMLElement.prototype.showPopover = function showPopover() {
    this.setAttribute('popover-open', '');
  };
});

afterAll(() => {
  HTMLElement.prototype.showPopover = originalShowPopover;
});

beforeEach(() => {
  vi.restoreAllMocks();
  serverScopeMock.getProfileDetails
    .mockReset()
    .mockResolvedValue(
      details([{ method: 'atproto', methodLabel: 'AT Protocol', value: 'alice.example' }])
    );
  serverScopeMock.serverId = 'server-1';
  serverScopeMock.permissions.loaded = true;
  serverScopeMock.permissions.canAdminViewUsers = false;
  serverScopeMock.permissions.canAdminManageAccounts = false;
  serverScopeMock.permissions.canManageBots = false;
  serverScopeMock.permissions.canStartDMs = true;
  serverScopeMock.accountId = 'viewer-1';
  serverScopeMock.currentUser.user = { id: 'viewer-1' };
  serverScopeMock.projection.rooms.clear();
  toast.clear();
  writeClipboardText.mockReset();
  writeClipboardText.mockResolvedValue(undefined);
  liveProfileState.bio = null;
  liveProfileState.timezone = null;
  viewerSettingsState.timeFormat = TimeFormat.TIME_FORMAT_24_HOUR;
  Object.defineProperty(navigator, 'clipboard', {
    value: { writeText: writeClipboardText },
    configurable: true
  });
});

describe('UserContextMenu', () => {
  it('shows cached identities on reopen while a stale lookup refreshes', async () => {
    const first = renderMenu();
    await expect.poll(() => first.container.textContent).toContain('alice.example');
    first.unmount();
    // Let any zero-delay cache eviction run before reopening.
    await new Promise((resolve) => setTimeout(resolve, 0));

    // Move past the session cache's freshness window while the popup is closed.
    vi.spyOn(Date, 'now').mockReturnValue(Date.now() + 31_000);
    const refresh = Promise.withResolvers<UserProfileDetails>();
    serverScopeMock.getProfileDetails.mockReturnValueOnce(refresh.promise);
    const second = renderMenu();
    await expect.poll(() => serverScopeMock.getProfileDetails.mock.calls.length).toBe(2);
    expect(second.container.textContent).toContain('alice.example');
    refresh.resolve(details([]));
    await expect.poll(() => second.container.textContent).not.toContain('alice.example');
  });

  it.each(['server-1', 'server-2'])(
    'links own profile settings within %s and closes the menu',
    (serverId) => {
      serverScopeMock.serverId = serverId;
      serverScopeMock.accountId = user.id;
      serverScopeMock.permissions.loaded = false;
      const onClose = vi.fn();
      const { container } = renderMenu({ onClose });
      const link = linkWithText(container, 'Edit profile')!;

      expect(link).not.toBeNull();
      expect(link.getAttribute('href')).toBe(`/chat/${serverId}.example.test/settings/profile`);
      link.addEventListener('click', (event) => event.preventDefault());
      link.click();
      expect(onClose).toHaveBeenCalledOnce();
    }
  );

  it('does not offer own-profile settings for another account', () => {
    const { container } = renderMenu();
    expect(linkWithText(container, 'Edit profile')).toBeNull();
  });

  it.each([{ isBot: true }, { deleted: true }])(
    'does not offer own-profile settings for %o',
    (identity) => {
      serverScopeMock.accountId = user.id;
      const { container } = renderMenu({ user: { ...user, ...identity } });
      expect(linkWithText(container, 'Edit profile')).toBeNull();
    }
  );

  it('renders the user profile content', async () => {
    const { container } = renderMenu();

    await expect.element(q(container, '[role="dialog"]')).toBeInTheDocument();
    expect(container.textContent).toContain('Alice Example');
    expect(container.textContent).toContain('@alice');
  });

  it('shows a bio and local time when the user shares them', () => {
    vi.spyOn(Date, 'now').mockReturnValue(Date.parse('2025-04-27T14:30:00Z'));
    liveProfileState.bio = 'I build chat software.';
    liveProfileState.timezone = 'Europe/Berlin';
    const { container } = renderMenu();
    const dialog = q(container, '[role="dialog"]');

    expect(q(dialog ?? document.body, '[data-testid="user-bio"]')?.textContent).toBe(
      'I build chat software.'
    );
    expect(dialog?.textContent).toContain('Europe/Berlin');
    expect(dialog?.textContent).toContain('16:30');
  });

  it('uses the viewer preferred 12-hour format for another user local time', () => {
    vi.spyOn(Date, 'now').mockReturnValue(Date.parse('2025-04-27T14:30:00Z'));
    viewerSettingsState.timeFormat = TimeFormat.TIME_FORMAT_12_HOUR;
    liveProfileState.timezone = 'Europe/Berlin';
    const { container } = renderMenu();

    expect(q(container, '[role="dialog"]')?.textContent).toMatch(/04:30\s*pm/i);
  });

  it('uses profile fields from the supplied user before a live update arrives', () => {
    vi.spyOn(Date, 'now').mockReturnValue(Date.parse('2025-04-27T14:30:00Z'));
    const { container } = renderMenu({
      user: {
        ...user,
        bio: 'Cached profile bio',
        timezone: 'Europe/Berlin'
      }
    });

    expect(q(container, '[role="dialog"]')?.textContent).toContain('Cached profile bio');
    expect(q(container, '[role="dialog"]')?.textContent).toContain('Europe/Berlin');
    expect(q(container, '[role="dialog"]')?.textContent).toContain('16:30');
  });

  it('calls the supplied profile callback and closes the menu', () => {
    const onClose = vi.fn();
    const onOpenProfile = vi.fn();
    const { container } = renderMenu({ onClose, onOpenProfile });
    const viewProfile = buttonWithText(container, 'View profile');

    viewProfile?.click();

    expect(onOpenProfile).toHaveBeenCalledExactlyOnceWith('user-1');
    expect(onClose).toHaveBeenCalledOnce();
  });

  it('opens a profile without a direct message or permission to create one', () => {
    serverScopeMock.permissions.canStartDMs = false;
    const onClose = vi.fn();
    const onOpenProfile = vi.fn();
    const { container } = renderMenu({ onClose, onOpenProfile });
    const viewProfile = buttonWithText(container, 'View profile');

    expect(viewProfile?.disabled).toBe(false);
    viewProfile?.click();

    expect(onOpenProfile).toHaveBeenCalledExactlyOnceWith('user-1');
    expect(onClose).toHaveBeenCalledOnce();
  });

  it('keeps profile navigation available for an existing direct message without DM-create permission', () => {
    serverScopeMock.permissions.canStartDMs = false;
    serverScopeMock.projection.rooms.set('dm-1', {
      room: { kind: RoomKind.DM },
      viewerState: { isMember: true },
      memberUserIds: ['viewer-1', 'user-1']
    });
    const onOpenProfile = vi.fn();
    const { container } = renderMenu({ onOpenProfile });
    const viewProfile = buttonWithText(container, 'View profile');

    expect(viewProfile?.disabled).toBe(false);
    viewProfile?.click();

    expect(onOpenProfile).toHaveBeenCalledExactlyOnceWith('user-1');
  });

  it('omits the profile action outside a room', () => {
    const { container } = renderMenu();

    expect(buttonWithText(container, 'View profile')).toBeNull();
  });

  it('renders custom status as its own profile line', async () => {
    const { container } = renderMenu({
      user: {
        ...user,
        customStatus: {
          emoji: '🍜',
          text: 'chatto:status:out_for_lunch',
          expiresAt: null
        }
      }
    });

    await expect.element(q(container, '[role="dialog"]')).toBeInTheDocument();
    expect(q(container, '[data-testid="profile-name"]')?.textContent?.trim()).toBe('Alice Example');
    expect(q(container, '[aria-label="🍜 Out for lunch"]')).toBeTruthy();
    expect(container.textContent).toContain('Out for lunch');
  });

  it('shows Open conversation only when allowed', async () => {
    const hidden = renderMenu({ canSendMessage: false });
    expect(q(hidden.container, '[data-testid="profile-action-message"]')).toBeNull();
    hidden.unmount();

    const visible = renderMenu({ canSendMessage: true });
    await expect
      .element(q(visible.container, '[data-testid="profile-action-message"]'))
      .toBeInTheDocument();
  });

  it('shows the selected user admin page only when its permission is loaded and granted', async () => {
    serverScopeMock.permissions.loaded = false;
    serverScopeMock.permissions.canAdminViewUsers = true;
    const loading = renderMenu();
    expect(linkWithText(loading.container, 'View in Server Admin')).toBeNull();
    loading.unmount();

    serverScopeMock.permissions.loaded = true;
    serverScopeMock.permissions.canAdminViewUsers = false;
    const denied = renderMenu();
    expect(linkWithText(denied.container, 'View in Server Admin')).toBeNull();
    denied.unmount();

    serverScopeMock.permissions.canAdminViewUsers = true;
    const allowed = renderMenu();
    const adminLink = linkWithText(allowed.container, 'View in Server Admin');

    await expect.element(adminLink).toBeInTheDocument();
    expect(adminLink?.getAttribute('href')).toBe(
      '/chat/server-1.example.test/manage/server/members/user-1'
    );
  });

  it('closes when opening the selected user in Server Admin', () => {
    serverScopeMock.permissions.canAdminViewUsers = true;
    const onClose = vi.fn();
    const { container } = renderMenu({ onClose });
    const adminLink = linkWithText(container, 'View in Server Admin')!;
    adminLink.addEventListener('click', (event) => event.preventDefault());

    adminLink.click();

    expect(onClose).toHaveBeenCalledOnce();
  });

  it('separates the profile and actions with sibling menu surfaces', () => {
    serverScopeMock.permissions.canAdminViewUsers = true;
    const { container } = renderMenu({
      canSendMessage: true,
      canBanFromRoom: true,
      onOpenProfile: vi.fn()
    });
    const dialog = q(container, '[role="dialog"]')!;
    const profile = q(dialog, '[data-testid="user-menu-profile"]')!;
    const sections = dialog.querySelectorAll('.menu-section');
    const quickActions = Array.from(
      profile.querySelectorAll('[data-testid^="profile-action-"]')
    ).map((action) => action.getAttribute('aria-label') ?? action.textContent?.trim());
    const actionLabels = Array.from(sections[0]!.querySelectorAll('button, a')).map((action) =>
      action.textContent?.trim()
    );

    expect(profile.textContent).toContain('Alice Example');
    expect(quickActions).toEqual(['Open conversation', 'Search messages']);
    expect(sections).toHaveLength(2);
    expect(actionLabels).toEqual(['View profile', 'View in Server Admin', 'Remove from room']);
    const actionIcons = Array.from(dialog.querySelectorAll('.menu-entry > .menu-entry-leading'));
    expect(
      actionIcons.map((icon) =>
        Array.from(icon.classList).find((className) => className.startsWith('icon-[uil--'))
      )
    ).toEqual([
      'icon-[uil--user]',
      'icon-[uil--servers]',
      'icon-[uil--user-minus]',
      'icon-[uil--copy]'
    ]);
    expect(sections[1]?.textContent).toContain('Copy user ID');
    expect(profile.parentElement).toBe(sections[0]?.parentElement);
    expect(sections[0]?.parentElement).toBe(sections[1]?.parentElement);
    expect(dialog.querySelector('[class~="border-t"], [role="separator"]')).toBeNull();
  });

  it('mentions the user through the host and closes the menu', async () => {
    const onMention = vi.fn();
    const onClose = vi.fn();
    const { container } = renderMenu({ onMention, onClose });

    (q(container, '[data-testid="profile-action-mention"]') as HTMLButtonElement).click();

    expect(onMention).toHaveBeenCalledWith('alice');
    expect(onClose).toHaveBeenCalledOnce();
  });

  it('hides Mention without a host composer and all quick actions for a deleted user', () => {
    const withoutHost = renderMenu({ canSendMessage: true });
    expect(q(withoutHost.container, '[data-testid="profile-action-mention"]')).toBeNull();
    withoutHost.unmount();

    const deleted = renderMenu({ user: { ...user, deleted: true }, onMention: vi.fn() });
    expect(q(deleted.container, '[data-testid^="profile-action-"]')).toBeNull();
  });

  it("searches the user's newest messages and opens the search page", () => {
    const onClose = vi.fn();
    const { container } = renderMenu({ onClose });

    (q(container, '[data-testid="profile-action-search"]') as HTMLButtonElement).click();

    expect(onClose).toHaveBeenCalledOnce();
    expect(serverScopeMock.messageSearch.search).toHaveBeenCalledWith(
      expect.objectContaining({ query: 'from:alice' })
    );
    expect(gotoMock).toHaveBeenCalledWith('/chat/server-1.example.test/search');
  });

  it('shows assigned roles in the header, below the name', async () => {
    serverScopeMock.getProfileDetails.mockResolvedValue({
      roles: ['moderator'],
      createdAt: null,
      verifiedIdentities: []
    });
    const { container } = renderMenu();
    const header = q(container, '[data-testid="profile-header"]')!;
    await expect
      .poll(() => header.querySelector('[data-testid="profile-roles"]')?.textContent)
      .toContain('moderator');
    expect(
      q(container, '[data-testid="profile-details"] [data-testid="profile-roles"]')
    ).toBeNull();
  });

  it('shows Copy user ID last and copies the exact user ID', async () => {
    const onClose = vi.fn();
    const { container } = renderMenu({ onClose });
    const copyUserId = q(container, '[data-testid="copy-user-id"]') as HTMLButtonElement;
    const dialogButtons = q(container, '[role="dialog"]')?.querySelectorAll('button');

    await expect.element(copyUserId).toHaveTextContent('Copy user ID');
    expect(dialogButtons?.item((dialogButtons?.length ?? 0) - 1)).toBe(copyUserId);

    copyUserId.click();

    await vi.waitFor(() => expect(writeClipboardText).toHaveBeenCalledWith('user-1'));
    expect(onClose).toHaveBeenCalledOnce();
    expect(writeClipboardText.mock.invocationCallOrder[0]).toBeLessThan(
      onClose.mock.invocationCallOrder[0]!
    );
    expect(getToasts().map((item) => item.message)).toContain('Copied to clipboard');
  });

  it('calls send and close callbacks when sending a message', () => {
    const onSendMessage = vi.fn();
    const onClose = vi.fn();
    const { container } = renderMenu({ canSendMessage: true, onSendMessage, onClose });

    (q(container, '[data-testid="profile-action-message"]') as HTMLButtonElement | null)?.click();

    expect(onSendMessage).toHaveBeenCalledOnce();
    expect(onClose).toHaveBeenCalledOnce();
  });

  it('closes on Escape', () => {
    const onClose = vi.fn();
    renderMenu({ onClose });

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));

    expect(onClose).toHaveBeenCalledOnce();
  });
  describe('Manage bot link', () => {
    const bot = {
      ...user,
      id: 'bot-1',
      login: 'helper_bot',
      displayName: 'Helper Bot',
      isBot: true,
      bot: { ownerUserId: 'viewer-1' }
    };

    it('lets the bot owner open the bot management page', async () => {
      const onClose = vi.fn();
      const { container } = renderMenu({ user: bot, onClose });
      const link = linkWithText(container, 'Manage bot');

      await expect.element(link).toBeInTheDocument();
      expect(link?.getAttribute('href')).toBe(
        '/chat/server-1.example.test/manage/server/bots/bot-1'
      );
      link!.addEventListener('click', (event) => event.preventDefault());
      link!.click();
      expect(onClose).toHaveBeenCalledOnce();
    });

    it('hides the link from members who do not own or manage the bot', () => {
      const { container } = renderMenu({ user: { ...bot, bot: { ownerUserId: 'someone-else' } } });
      expect(linkWithText(container, 'Manage bot')).toBeNull();
    });

    it.each(['canManageBots', 'canAdminManageAccounts'] as const)(
      'shows the link to a bot manager through %s',
      async (permission) => {
        serverScopeMock.permissions[permission] = true;
        const { container } = renderMenu({
          user: { ...bot, bot: { ownerUserId: 'someone-else' } }
        });
        await expect.element(linkWithText(container, 'Manage bot')).toBeInTheDocument();
      }
    );

    it('never shows the link for a human account', () => {
      serverScopeMock.permissions.canManageBots = true;
      const { container } = renderMenu();
      expect(linkWithText(container, 'Manage bot')).toBeNull();
    });
  });
});
