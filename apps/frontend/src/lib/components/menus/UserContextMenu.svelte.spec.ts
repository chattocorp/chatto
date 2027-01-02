import type { UserProfileDetails, VerifiedIdentity } from '@chatto/client/api/users';
import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import { RoomKind } from '@chatto/api-types/api/v1/rooms_pb';
import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';

import { q } from '$lib/test-utils';
import { getToasts, toast } from '$lib/ui/toast';
import UserContextMenu from './UserContextMenu.svelte';

/** Profile details without roles or account age, carrying the given identities. */
function details(verifiedIdentities: VerifiedIdentity[]): UserProfileDetails {
  return { roles: [], createdAt: null, verifiedIdentities };
}

const serverScopeMock = vi.hoisted(() => ({
  serverId: 'server-1',
  getProfileDetails: vi.fn<() => Promise<UserProfileDetails>>(),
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
  '$lib/state/servers/serverUi',
  async () => (await import('$lib/test-utils/serverUiMock')).serverUiIsStore
);

vi.mock('$lib/navigation', () => ({
  segmentToServerId: vi.fn(),
  serverIdToSegment: (serverId: string) => `${serverId}.example.test`
}));

vi.mock('$lib/state/servers/scope.svelte', () => ({
  hasServerScope: () => true,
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
      mentionRoles: { roles: [], load: async () => true }
    }
  })
}));

vi.mock('$lib/state/userProfiles.svelte', () => ({
  getLiveDisplayName: (_userId: string, fallback: string) => fallback,
  getLiveLogin: (_userId: string, fallback: string) => fallback,
  getLiveAvatarUrl: (_userId: string, fallback: string | null) => fallback,
  getLiveAvatarUrlLarge: (_userId: string, fallback: string | null) => fallback,
  isCustomStatusActive: (status: unknown) => !!status,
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
      anchor: document.body,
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
  Object.defineProperty(navigator, 'clipboard', {
    value: { writeText: writeClipboardText },
    configurable: true
  });
});

describe('UserContextMenu', () => {
  it('does not offer own-profile settings for another account', async () => {
    const { container } = await renderMenu();
    expect(linkWithText(container, 'Edit profile')).toBeNull();
  });

  it.each([{ isBot: true }, { deleted: true }])(
    'does not offer own-profile settings for %o',
    async (identity) => {
      serverScopeMock.accountId = user.id;
      const { container } = await renderMenu({ user: { ...user, ...identity } });
      expect(linkWithText(container, 'Edit profile')).toBeNull();
    }
  );

  it('renders the user profile content', async () => {
    const { container } = await renderMenu();

    await expect.element(q(container, '[role="dialog"]')).toBeInTheDocument();
    expect(container.textContent).toContain('Alice Example');
    expect(container.textContent).toContain('@alice');
  });

  it('calls the supplied profile callback and closes the menu', async () => {
    const onClose = vi.fn();
    const onOpenProfile = vi.fn();
    const { container } = await renderMenu({ onClose, onOpenProfile });
    const viewProfile = buttonWithText(container, 'View profile');

    viewProfile?.click();

    expect(onOpenProfile).toHaveBeenCalledExactlyOnceWith('user-1');
    expect(onClose).toHaveBeenCalledOnce();
  });

  it('opens a profile without a direct message or permission to create one', async () => {
    serverScopeMock.permissions.canStartDMs = false;
    const onClose = vi.fn();
    const onOpenProfile = vi.fn();
    const { container } = await renderMenu({ onClose, onOpenProfile });
    const viewProfile = buttonWithText(container, 'View profile');

    expect(viewProfile?.disabled).toBe(false);
    viewProfile?.click();

    expect(onOpenProfile).toHaveBeenCalledExactlyOnceWith('user-1');
    expect(onClose).toHaveBeenCalledOnce();
  });

  it('keeps profile navigation available for an existing direct message without DM-create permission', async () => {
    serverScopeMock.permissions.canStartDMs = false;
    serverScopeMock.projection.rooms.set('dm-1', {
      room: { kind: RoomKind.DM },
      viewerState: { isMember: true },
      memberUserIds: ['viewer-1', 'user-1']
    });
    const onOpenProfile = vi.fn();
    const { container } = await renderMenu({ onOpenProfile });
    const viewProfile = buttonWithText(container, 'View profile');

    expect(viewProfile?.disabled).toBe(false);
    viewProfile?.click();

    expect(onOpenProfile).toHaveBeenCalledExactlyOnceWith('user-1');
  });

  it('omits the profile action outside a room', async () => {
    const { container } = await renderMenu();

    expect(buttonWithText(container, 'View profile')).toBeNull();
  });

  it('shows the name and login above the commands', async () => {
    const { container } = await renderMenu();

    await expect.element(q(container, '[role="dialog"]')).toBeInTheDocument();
    expect(q(container, '[data-testid="profile-name"]')?.textContent?.trim()).toBe('Alice Example');
    expect(container.textContent).toContain('@alice');
  });

  it('shows Open conversation only when allowed', async () => {
    const hidden = await renderMenu({ canSendMessage: false });
    expect(hidden.container.textContent).not.toContain('Open conversation');
    await hidden.unmount();

    const visible = await renderMenu({ canSendMessage: true });
    await expect
      .element(buttonWithText(visible.container, 'Open conversation'))
      .toBeInTheDocument();
  });

  it('shows the custom status the host knows, and announces an emoji-only status', async () => {
    const withText = await renderMenu({
      user: { ...user, customStatus: { emoji: '🌴', text: 'Vacation' } }
    });
    await expect
      .element(q(withText.container, '[data-testid="profile-custom-status"]'))
      .toMatchTextContent('Vacation');
    await withText.unmount();

    const emojiOnly = await renderMenu({
      user: { ...user, customStatus: { emoji: '🌴', text: '' } }
    });
    const row = q(emojiOnly.container, '[data-testid="profile-custom-status"]');
    await expect.element(row).toBeInTheDocument();
    // The leading emoji is hidden from assistive technology; the row repeats it.
    expect(row!.querySelector('.sr-only')?.textContent).toBe('🌴');
  });

  it('uses the large avatar for the sharp image and the list size for the backdrop', async () => {
    const { container } = await renderMenu({
      user: { ...user, avatarUrl: '/small.jpg', avatarUrlLarge: '/large.jpg' }
    });
    const hero = q(container, '[data-testid="profile-hero-avatar"]');
    await expect.element(hero).toBeInTheDocument();
    const sources = Array.from(hero!.querySelectorAll('img')).map(
      (img) => new URL(img.src).pathname
    );
    expect(sources).toEqual(['/small.jpg', '/large.jpg']);
  });

  it('shows the presence badge, except for an offline bot', async () => {
    const human = await renderMenu();
    await expect
      .element(q(human.container, '[data-testid="profile-presence"]'))
      .toMatchTextContent('Online');
    await human.unmount();

    const bot = await renderMenu({
      user: {
        ...user,
        isBot: true,
        bot: { ownerUserId: 'owner-1' },
        presenceStatus: PresenceStatus.OFFLINE
      }
    });
    await expect
      .element(q(bot.container, '[data-testid="profile-hero-avatar"]'))
      .toBeInTheDocument();
    expect(q(bot.container, '[data-testid="profile-presence"]')).toBeNull();
  });

  it('never offers Open conversation for a deleted user', async () => {
    const { container } = await renderMenu({
      user: { ...user, deleted: true },
      canSendMessage: true
    });
    await expect.element(q(container, '[role="dialog"]')).toBeInTheDocument();
    expect(container.textContent).not.toContain('Open conversation');
  });

  it('shows the selected user admin page only when its permission is loaded and granted', async () => {
    serverScopeMock.permissions.loaded = false;
    serverScopeMock.permissions.canAdminViewUsers = true;
    const loading = await renderMenu();
    expect(linkWithText(loading.container, 'View in Server Admin')).toBeNull();
    await loading.unmount();

    serverScopeMock.permissions.loaded = true;
    serverScopeMock.permissions.canAdminViewUsers = false;
    const denied = await renderMenu();
    expect(linkWithText(denied.container, 'View in Server Admin')).toBeNull();
    await denied.unmount();

    serverScopeMock.permissions.canAdminViewUsers = true;
    const allowed = await renderMenu();
    const adminLink = linkWithText(allowed.container, 'View in Server Admin');

    await expect.element(adminLink).toBeInTheDocument();
    expect(adminLink?.getAttribute('href')).toBe(
      '/chat/server-1.example.test/manage/server/members/user-1'
    );
  });

  it('closes when opening the selected user in Server Admin', async () => {
    serverScopeMock.permissions.canAdminViewUsers = true;
    const onClose = vi.fn();
    const { container } = await renderMenu({ onClose });
    const adminLink = linkWithText(container, 'View in Server Admin')!;
    adminLink.addEventListener('click', (event) => event.preventDefault());

    adminLink.click();

    expect(onClose).toHaveBeenCalledOnce();
  });

  it('separates the profile and actions with sibling menu surfaces', async () => {
    serverScopeMock.permissions.canAdminViewUsers = true;
    const { container } = await renderMenu({
      canSendMessage: true,
      canBanFromRoom: true,
      onOpenProfile: vi.fn()
    });
    const dialog = q(container, '[role="dialog"]')!;
    const profile = q(dialog, '[data-testid="user-menu-profile"]')!;
    const sections = dialog.querySelectorAll('.menu-section');
    const actionLabels = Array.from(sections[0]!.querySelectorAll('button, a')).map((action) =>
      action.textContent?.trim()
    );

    expect(profile.textContent).toContain('Alice Example');
    expect(sections).toHaveLength(1);
    expect(actionLabels).toEqual([
      'Open conversation',
      'View profile',
      'View in Server Admin',
      'Copy user ID',
      'Remove from room'
    ]);
    const actionIcons = Array.from(dialog.querySelectorAll('.menu-entry > .menu-entry-leading'));
    expect(
      actionIcons.map((icon) =>
        Array.from(icon.classList).find((className) => className.startsWith('icon-[uil--'))
      )
    ).toEqual([
      'icon-[uil--comment-alt-message]',
      'icon-[uil--user]',
      'icon-[uil--servers]',
      'icon-[uil--copy]',
      'icon-[uil--user-minus]'
    ]);
    expect(profile.parentElement).toBe(sections[0]?.parentElement);
    expect(dialog.querySelector('[class~="border-t"], [role="separator"]')).toBeNull();
  });

  it('shows assigned roles in the header, below the name', async () => {
    serverScopeMock.getProfileDetails.mockResolvedValue({
      roles: ['moderator'],
      createdAt: null,
      verifiedIdentities: []
    });
    const { container } = await renderMenu();
    const header = q(container, '[data-testid="profile-header"]')!;
    await expect
      .poll(() => header.querySelector('[data-testid="profile-roles"]')?.textContent)
      .toContain('moderator');
    expect(
      q(container, '[data-testid="profile-details"] [data-testid="profile-roles"]')
    ).toBeNull();
  });

  it('shows Copy user ID as the last command without removal and copies the exact user ID', async () => {
    const onClose = vi.fn();
    const { container } = await renderMenu({ onClose });
    const copyUserId = q(container, '[data-testid="copy-user-id"]') as HTMLButtonElement;
    const dialogButtons = q(container, '[role="dialog"]')?.querySelectorAll('button');

    await expect.element(copyUserId).toMatchTextContent('Copy user ID');
    expect(dialogButtons?.item((dialogButtons?.length ?? 0) - 1)).toBe(copyUserId);

    copyUserId.click();

    await vi.waitFor(() => expect(writeClipboardText).toHaveBeenCalledWith('user-1'));
    expect(onClose).toHaveBeenCalledOnce();
    expect(writeClipboardText.mock.invocationCallOrder[0]).toBeLessThan(
      onClose.mock.invocationCallOrder[0]!
    );
    expect(getToasts().map((item) => item.message)).toContain('Copied to clipboard');
  });

  it('closes before a pending user ID write fails and reports the failure', async () => {
    const write = Promise.withResolvers<void>();
    writeClipboardText.mockReturnValueOnce(write.promise);
    const onClose = vi.fn();
    const { container } = await renderMenu({ onClose });
    const copyUserId = q(container, '[data-testid="copy-user-id"]') as HTMLButtonElement;

    copyUserId.click();

    expect(writeClipboardText).toHaveBeenCalledWith('user-1');
    expect(onClose).toHaveBeenCalledOnce();
    expect(getToasts()).toHaveLength(0);

    write.reject(new Error('denied'));
    await vi.waitFor(() =>
      expect(getToasts()).toMatchObject([
        {
          tone: 'error',
          message: 'Could not copy to clipboard. Select the text and copy it manually.'
        }
      ])
    );
  });

  it('calls send and close callbacks when sending a message', async () => {
    const onSendMessage = vi.fn();
    const onClose = vi.fn();
    const { container } = await renderMenu({ canSendMessage: true, onSendMessage, onClose });

    buttonWithText(container, 'Open conversation')?.click();

    expect(onSendMessage).toHaveBeenCalledOnce();
    expect(onClose).toHaveBeenCalledOnce();
  });

  it('closes on Escape', async () => {
    const onClose = vi.fn();
    await renderMenu({ onClose });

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
      const { container } = await renderMenu({ user: bot, onClose });
      const link = linkWithText(container, 'Manage bot');

      await expect.element(link).toBeInTheDocument();
      expect(link?.getAttribute('href')).toBe(
        '/chat/server-1.example.test/manage/server/bots/bot-1'
      );
      link!.addEventListener('click', (event) => event.preventDefault());
      link!.click();
      expect(onClose).toHaveBeenCalledOnce();
    });

    it('hides the link from members who do not own or manage the bot', async () => {
      const { container } = await renderMenu({
        user: { ...bot, bot: { ownerUserId: 'someone-else' } }
      });
      expect(linkWithText(container, 'Manage bot')).toBeNull();
    });

    it.each(['canManageBots', 'canAdminManageAccounts'] as const)(
      'shows the link to a bot manager through %s',
      async (permission) => {
        serverScopeMock.permissions[permission] = true;
        const { container } = await renderMenu({
          user: { ...bot, bot: { ownerUserId: 'someone-else' } }
        });
        await expect.element(linkWithText(container, 'Manage bot')).toBeInTheDocument();
      }
    );

    it('never shows the link for a human account', async () => {
      serverScopeMock.permissions.canManageBots = true;
      const { container } = await renderMenu();
      expect(linkWithText(container, 'Manage bot')).toBeNull();
    });
  });
});
