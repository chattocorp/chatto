import { serverConfig } from './frontendConfig';
import '../app.css';
import ServerSignOutModal from '../routes/chat/modals/ServerSignOutModal.svelte';
import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { SvelteSet } from 'svelte/reactivity';
import { tick } from 'svelte';

import { NotificationSignalKind } from '@chatto/client/api/notifications';
import { q } from '$lib/test-utils';
import { page } from '$app/state';

const connectionLostServers = new SvelteSet<string>();
const otherServerIds = new SvelteSet<string>();

const { mocks } = vi.hoisted(() => {
  return {
    mocks: {
      notificationPath: vi.fn().mockReturnValue('/chat/remote.example.com/room-1'),
      getAuthenticatedServerState: vi.fn(),
      getViewerStateViaConnect: vi.fn(),
      createRoomDirectoryAPI: vi.fn(),
      listRooms: vi.fn(),
      goto: vi.fn(),
      pushState: vi.fn(),
      markNavigationServerAsRead: vi.fn().mockResolvedValue(true),
      startRemoteReauthentication: vi.fn(),
      signOutCurrentServer: vi.fn(),
      hardRedirectAfterSignOut: vi.fn(),
      recoverServer: vi.fn().mockResolvedValue(undefined),
      beginOriginReauthentication: vi.fn(),
      isOriginServer: vi.fn<(serverId: string) => boolean>(() => false),
      writeClipboardText: vi.fn(),
      toastError: vi.fn(),
      toastSuccess: vi.fn(),
      appUi: {
        disableRoomCallWideFor: vi.fn()
      },
      showConnectionLostIcon: false,
      realtimeUnsupported: false,
      server: {
        id: 'remote',
        url: 'https://remote.example.com',
        name: 'Remote Chatto',
        iconUrl: null,
        token: 'token' as string | null,
        userId: 'user-1',
        userLogin: 'alice',
        userDisplayName: 'Alice',
        userAvatarUrl: null,
        reauthRequiredAt: null as number | null,
        addedAt: 0
      },
      store: {
        isAuthenticated: true,
        projection: { viewer: {} as object | null },
        notifications: {
          fetch: vi.fn().mockResolvedValue(undefined),
          setUnreadNotificationCount: vi.fn(),
          unreadNotificationCount: 0,
          importantUnreadNotificationCount: 0,
          get attention() {
            return {
              unreadNotificationCount: this.unreadNotificationCount,
              importantUnreadNotificationCount: this.importantUnreadNotificationCount
            };
          },
          getNonDMNotification: vi.fn().mockReturnValue(null),
          getDMNotification: vi.fn().mockReturnValue(null),
          markRead: vi.fn()
        },
        roomUnread: {
          hasAnyUnread: true,
          captureSnapshotRevision: vi.fn().mockReturnValue(0),
          clear: vi.fn(),
          initRooms: vi.fn(),
          updateRooms: vi.fn(),
          resolveUnknownUnread: vi.fn(),
          setServerHasUnread: vi.fn(),
          setRoomUnread: vi.fn(),
          getFirstUnreadRoomId: vi.fn().mockReturnValue(null)
        },
        pendingHighlights: { set: vi.fn() },
        serverInfo: {
          supportsAllSessionsSignOut: false,
          supportsMarkServerRead: false,
          get blockingCompatibilityProblem() {
            return this.compatibility.status === 'unsupported' ? 'server-too-old' : null;
          },
          get canConnect() {
            return (
              this.compatibility.status !== 'unsupported' &&
              this.compatibility.status !== 'unreachable'
            );
          },
          name: 'Chatto',
          iconUrl: null as string | null,
          loading: false,
          version: '0.5.0',
          limitedFeatures: [] as import('@chatto/client/server/compatibility').ServerFeature[],
          compatibility: {
            status: 'supported',
            reason: 'version-confirmed'
          }
        },
        serverIndicator: vi.fn().mockReturnValue(null),
        /** Notification attention; it forwards to the notification mocks. */
        get attention() {
          const notifications = this.notifications;
          return {
            get counts() {
              return notifications.attention;
            },
            getNonDMNotification: notifications.getNonDMNotification,
            getDMNotification: notifications.getDMNotification
          };
        }
      }
    }
  };
});

// The store mock also carries the frontend UI state of its server.
vi.mock(
  '$lib/state/server/serverUi',
  async () => (await import('$lib/test-utils/serverUiMock')).serverUiIsStore
);

vi.mock('$lib/client', async () => ({
  ...(await import('$lib/test-utils/clientMock')).clientMockDefaults,
  serverRegistry: {
    get servers() {
      return [mocks.server, ...Array.from(otherServerIds, (id) => ({ ...mocks.server, id }))];
    },
    needsRecovery: () =>
      Boolean(
        mocks.server.token && mocks.server.reauthRequiredAt === null && !mocks.store.isAuthenticated
      ),
    recoverServer: mocks.recoverServer,
    isOriginServer: mocks.isOriginServer,
    getServer: vi.fn((id: string) => (id === mocks.server.id ? mocks.server : undefined)),
    tryGetStore: vi.fn(() => mocks.store),
    getStore: vi.fn(() => mocks.store)
  },
  serverConnectionManager: {
    getClient: vi.fn(() => ({
      realtimeUnsupported: mocks.realtimeUnsupported,
      get showConnectionLostIcon() {
        return connectionLostServers.has('remote') || mocks.showConnectionLostIcon;
      },
      connectBaseUrl: 'https://remote.example.com/api/connect',
      bearerToken: 'token'
    }))
  }
}));

vi.mock('$lib/notificationPath', () => ({ notificationPath: mocks.notificationPath }));

vi.mock('$app/state', () => ({
  page: {
    data: { serverInfo: { setupRequired: false } },
    route: { id: '/setup' },
    params: {
      serverId: 'other-server',
      roomId: undefined
    }
  }
}));

vi.mock('$app/navigation', () => ({
  invalidateAll: vi.fn(),
  goto: mocks.goto,
  pushState: mocks.pushState
}));

vi.mock('$app/paths', () => ({
  resolve: (path: string, params?: Record<string, string>) =>
    path.replace('[serverId]', params?.serverId ?? '').replace('[roomId]', params?.roomId ?? '')
}));

vi.mock('$lib/hooks', () => ({
  useTabResumeCallback: (callback: () => void) => {
    void callback();
  }
}));

vi.mock('$lib/state/appUi.svelte', () => ({
  getAppUiState: () => mocks.appUi
}));

vi.mock('@chatto/client/api/serverState', () => ({
  getAuthenticatedServerState: mocks.getAuthenticatedServerState
}));

vi.mock('@chatto/client/api/viewer', () => ({
  getViewerStateViaConnect: mocks.getViewerStateViaConnect
}));

vi.mock('@chatto/client/api/roomDirectory', () => ({
  RoomDirectoryScope: {
    ALL: 1,
    CHANNELS: 2,
    DMS: 3
  },
  RoomKind: {
    CHANNEL: 1,
    DM: 2
  },
  createRoomDirectoryAPI: mocks.createRoomDirectoryAPI
}));

vi.mock('$lib/navigation/readActions', () => ({
  markNavigationServerAsRead: mocks.markNavigationServerAsRead
}));

vi.mock('$lib/auth/reauth', () => ({
  startRemoteReauthentication: mocks.startRemoteReauthentication,
  cancelServerOAuthFlow: vi.fn(),
  beginOriginReauthentication: mocks.beginOriginReauthentication
}));

vi.mock('$lib/state/clientAccount', () => ({
  clientAccount: { signOutCurrentServer: mocks.signOutCurrentServer }
}));

vi.mock('$lib/auth/signOutRedirect', () => ({
  hardRedirectAfterSignOut: mocks.hardRedirectAfterSignOut
}));

vi.mock('$lib/ui/toast', () => ({
  toast: { error: mocks.toastError, success: mocks.toastSuccess }
}));

import { isRemoteSignInPending } from '$lib/auth/remoteSignIn.svelte';
import ServerSidebarEntry from './ServerSidebarEntry.svelte';
import { serverGutterOrder } from './state/serverGutterOrder.svelte';

/** Opens the server menu as a right-click does. */
function openServerMenu(icon: Element | null): void {
  icon?.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
}

/**
 * Left-clicks the icon link and reports whether a handler cancelled its
 * navigation. A window listener runs after Svelte's delegated handlers and
 * then stops the test page from following the link.
 */
function clickServerIcon(icon: Element | null): { defaultPrevented: boolean } {
  const result = { defaultPrevented: false };
  const stopNavigation = (event: MouseEvent) => {
    result.defaultPrevented = event.defaultPrevented;
    event.preventDefault();
  };
  window.addEventListener('click', stopNavigation);
  try {
    icon?.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, button: 0 }));
  } finally {
    window.removeEventListener('click', stopNavigation);
  }
  return result;
}

function serverState(overrides: Record<string, unknown> = {}) {
  return {
    name: 'Loaded Remote',
    logoUrl: null,
    viewerHasUnreadRooms: false,
    ...overrides
  };
}

function viewerState(overrides: Record<string, unknown> = {}) {
  return {
    user: {
      id: 'user-1',
      login: 'alice',
      displayName: 'Alice',
      presenceStatus: PresenceStatus.ONLINE,
      hasVerifiedEmail: true
    },
    canViewAdmin: false,
    canStartDMs: true,
    canAdminViewUsers: false,
    canAdminManageAccounts: false,
    canAssignRoles: false,
    canAdminViewRoles: false,
    canAdminManageRoles: false,
    canAdminViewSystem: false,
    canAdminViewAudit: false,
    ...overrides
  };
}

describe('ServerSidebarEntry', () => {
  let consoleErrorSpy: ReturnType<typeof vi.spyOn>;
  let consoleWarnSpy: ReturnType<typeof vi.spyOn>;

  beforeEach(() => {
    otherServerIds.clear();
    serverGutterOrder.save([]);
    consoleErrorSpy?.mockRestore();
    consoleWarnSpy?.mockRestore();
    consoleErrorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
    consoleWarnSpy = vi.spyOn(console, 'warn').mockImplementation(() => {});
    mocks.showConnectionLostIcon = false;
    mocks.realtimeUnsupported = false;
    connectionLostServers.clear();
    mocks.getAuthenticatedServerState.mockReset();
    mocks.getViewerStateViaConnect.mockReset();
    mocks.createRoomDirectoryAPI.mockReset();
    mocks.listRooms.mockReset();
    mocks.goto.mockClear();
    mocks.pushState.mockClear();
    mocks.markNavigationServerAsRead.mockClear();
    mocks.markNavigationServerAsRead.mockResolvedValue(true);
    mocks.startRemoteReauthentication.mockReset();
    mocks.startRemoteReauthentication.mockResolvedValue(undefined);
    mocks.signOutCurrentServer.mockReset();
    mocks.signOutCurrentServer.mockResolvedValue({ kind: 'soft', serverId: 'remote' });
    mocks.hardRedirectAfterSignOut.mockReset();
    mocks.beginOriginReauthentication.mockReset();
    mocks.isOriginServer.mockReset();
    mocks.isOriginServer.mockReturnValue(false);
    mocks.server.url = 'https://remote.example.com';
    mocks.server.reauthRequiredAt = null;
    mocks.server.token = 'token';
    page.params.serverId = 'other-server';
    mocks.recoverServer.mockReset();
    mocks.recoverServer.mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: mocks.writeClipboardText },
      configurable: true
    });
    mocks.writeClipboardText.mockReset();
    mocks.writeClipboardText.mockResolvedValue(undefined);
    mocks.toastError.mockReset();
    mocks.toastSuccess.mockReset();
    mocks.appUi.disableRoomCallWideFor.mockClear();
    mocks.getAuthenticatedServerState.mockResolvedValue(serverState());
    mocks.getViewerStateViaConnect.mockResolvedValue(viewerState());
    mocks.store.isAuthenticated = true;
    mocks.listRooms.mockResolvedValue([]);
    mocks.createRoomDirectoryAPI.mockReturnValue({ listRooms: mocks.listRooms });
    mocks.store.notifications.fetch.mockClear();
    mocks.store.notifications.fetch.mockResolvedValue(undefined);
    mocks.store.notifications.setUnreadNotificationCount.mockClear();
    mocks.store.notifications.unreadNotificationCount = 0;
    mocks.store.notifications.importantUnreadNotificationCount = 0;
    mocks.store.notifications.getNonDMNotification.mockReturnValue(null);
    mocks.store.notifications.getDMNotification.mockReturnValue(null);
    mocks.store.notifications.markRead.mockClear();
    mocks.notificationPath.mockReturnValue('/chat/remote.example.com/room-1');
    mocks.store.roomUnread.clear.mockClear();
    mocks.store.roomUnread.captureSnapshotRevision.mockClear();
    mocks.store.roomUnread.captureSnapshotRevision.mockReturnValue(0);
    mocks.store.roomUnread.initRooms.mockClear();
    mocks.store.roomUnread.updateRooms.mockClear();
    mocks.store.roomUnread.resolveUnknownUnread.mockClear();
    mocks.store.roomUnread.setServerHasUnread.mockClear();
    mocks.store.roomUnread.setRoomUnread.mockClear();
    mocks.store.serverIndicator.mockReturnValue(null);
    mocks.store.projection.viewer = {};
    mocks.store.serverInfo.name = 'Loaded Remote';
    mocks.store.serverInfo.iconUrl = null;
    mocks.store.serverInfo.loading = false;
    mocks.store.serverInfo.supportsMarkServerRead = false;
    mocks.store.serverInfo.version = '0.5.0';
    mocks.store.serverInfo.limitedFeatures = [];
    mocks.store.serverInfo.compatibility = {
      status: 'supported',
      reason: 'version-confirmed'
    };
  });

  afterEach(() => {
    consoleErrorSpy.mockRestore();
    consoleWarnSpy.mockRestore();
  });

  it('opens the move actions from the keyboard and keeps navigation unchanged', async () => {
    otherServerIds.add('second');
    const { container } = render(ServerSidebarEntry, { props: { serverId: 'remote' } });
    const icon = q(container, '[data-testid="server-icon"]')!;
    expect(q(container, '[data-testid="server-home"]')).toBeNull();
    expect(icon.hasAttribute('aria-describedby')).toBe(false);
    icon.focus();
    icon.dispatchEvent(
      new KeyboardEvent('keydown', {
        key: 'F10',
        shiftKey: true,
        bubbles: true,
        cancelable: true
      })
    );
    await tick();
    await vi.waitFor(() => expect(document.activeElement?.getAttribute('role')).toBe('menuitem'));
    await expect.element(q(document.body, '[data-testid="move-server-up"]')).toBeDisabled();
    const down = q(document.body, '[data-testid="move-server-down"]')!;
    await expect.element(down).toBeEnabled();
    down.click();
    await tick();
    expect(serverGutterOrder.ordered(['remote', 'second'])).toEqual(['second', 'remote']);
    expect(document.activeElement).toBe(icon);
    expect(mocks.goto).not.toHaveBeenCalled();
  });

  it('moves the origin down and up like other servers without changing navigation', async () => {
    mocks.isOriginServer.mockImplementation((id) => id === 'remote');
    otherServerIds.add('second');
    const { container } = render(ServerSidebarEntry, { props: { serverId: 'remote' } });
    const icon = q(container, '[data-testid="server-icon"]')!;
    expect(q(container, '[data-testid="server-home"]')).toBeNull();
    expect(icon.hasAttribute('aria-describedby')).toBe(false);
    openServerMenu(icon);
    await vi.waitFor(() => expect(q(document.body, '[data-testid="server-name"]')).not.toBeNull());
    await expect.element(q(document.body, '[data-testid="move-server-up"]')).toBeDisabled();
    const down = q(document.body, '[data-testid="move-server-down"]')!;
    await expect.element(down).toBeEnabled();
    down.click();
    await tick();
    expect(serverGutterOrder.ordered(['remote', 'second'], 'remote')).toEqual(['second', 'remote']);

    openServerMenu(icon);
    await vi.waitFor(() =>
      expect(q(document.body, '[data-testid="move-server-up"]')).not.toBeNull()
    );
    await expect.element(q(document.body, '[data-testid="move-server-down"]')).toBeDisabled();
    const up = q(document.body, '[data-testid="move-server-up"]')!;
    await expect.element(up).toBeEnabled();
    up.click();
    await tick();
    expect(serverGutterOrder.ordered(['remote', 'second'], 'remote')).toEqual(['remote', 'second']);
    expect(mocks.goto).not.toHaveBeenCalled();
  });

  it('opens server actions on right-click and marks the server as read', async () => {
    mocks.store.serverInfo.supportsMarkServerRead = true;
    const { container } = render(ServerSidebarEntry, {
      props: { serverId: 'remote' }
    });
    const icon = q(container, '[data-testid="server-icon"]') as HTMLAnchorElement;

    icon.dispatchEvent(
      new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 24, clientY: 36 })
    );
    await vi.waitFor(() => expect(document.body.textContent).toContain('Mark as read'));
    expect(q(document.body, '[data-testid="server-name"]')?.textContent?.trim()).toBe(
      'Loaded Remote'
    );
    expect(q(document.body, '[data-testid="server-hostname"]')?.textContent?.trim()).toBe(
      'remote.example.com'
    );
    expect(q(document.body, '[data-testid="server-problem-message"]')).toBeNull();

    const markRead = Array.from(document.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === 'Mark as read'
    );
    const remove = Array.from(document.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === 'Remove server'
    );
    await expect.element(markRead ?? null).toBeInTheDocument();
    await expect.element(markRead ?? null).toBeEnabled();
    await expect.element(remove ?? null).toBeInTheDocument();
    expect(markRead?.closest('.menu-section')).not.toBe(remove?.closest('.menu-section'));
    expect(q(document.body, '[role="separator"]')).toBeNull();
    markRead!.click();

    expect(mocks.markNavigationServerAsRead).toHaveBeenCalledWith('remote');
  });

  it('opens server actions from the unread badge', async () => {
    mocks.store.serverIndicator.mockReturnValue('unread');
    const { container } = render(ServerSidebarEntry, {
      props: { serverId: 'remote' }
    });
    const badge = q(container, '[data-testid="server-unread-dot"]')?.closest(
      'button'
    ) as HTMLButtonElement;

    badge.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));

    await vi.waitFor(() => expect(document.body.textContent).toContain('Mark as read'));
    await expect
      .element(q(document.body, '[role="menu"]'))
      .toHaveAttribute('aria-label', 'Actions for Loaded Remote');
  });

  it('groups information, hostname, and read actions and copies the displayed host', async () => {
    mocks.server.url = 'https://remote.example.com:8443/chat';
    const { container } = render(ServerSidebarEntry, {
      props: { serverId: 'remote' }
    });
    const icon = q(container, '[data-testid="server-icon"]') as HTMLAnchorElement;

    icon.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
    await vi.waitFor(() =>
      expect(document.querySelector('[data-testid="copy-server-hostname"]')).not.toBeNull()
    );

    const copyHostname = q(
      document.body,
      '[data-testid="copy-server-hostname"]'
    ) as HTMLButtonElement;
    await expect.element(copyHostname).toHaveTextContent('Copy server hostname');
    const actionLabels = Array.from(
      copyHostname.closest('.menu-section')!.querySelectorAll('[role="menuitem"]'),
      (item) => item.textContent?.trim()
    );
    expect(actionLabels).toEqual([
      'Server information',
      'Copy server link',
      'Copy server hostname',
      'Mark as read'
    ]);
    expect(q(document.body, '[data-testid="move-server-up"]')).toBeNull();
    expect(q(document.body, '[data-testid="move-server-down"]')).toBeNull();

    const remove = Array.from(document.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === 'Remove server'
    );
    expect(remove?.closest('.menu-section')).not.toBe(copyHostname.closest('.menu-section'));

    copyHostname.click();

    await vi.waitFor(() =>
      expect(mocks.writeClipboardText).toHaveBeenCalledWith('remote.example.com:8443')
    );
    expect(mocks.toastSuccess).toHaveBeenCalledWith('Copied to clipboard');
    await vi.waitFor(() =>
      expect(q(document.body, '[data-testid="copy-server-hostname"]')).toBeNull()
    );
  });

  it('copies the server root link with its scheme and port', async () => {
    mocks.server.url = 'https://remote.example.com:8443/chat';
    const { container } = render(ServerSidebarEntry, { props: { serverId: 'remote' } });
    const icon = q(container, '[data-testid="server-icon"]') as HTMLAnchorElement;
    icon.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
    await vi.waitFor(() =>
      expect(document.querySelector('[data-testid="copy-server-link"]')).not.toBeNull()
    );
    (document.querySelector('[data-testid="copy-server-link"]') as HTMLButtonElement).click();
    await vi.waitFor(() =>
      expect(mocks.writeClipboardText).toHaveBeenCalledWith('https://remote.example.com:8443/')
    );
    await vi.waitFor(() =>
      expect(document.querySelector('[data-testid="copy-server-link"]')).toBeNull()
    );
  });

  it('hides Remove server for a locked registration', async ({ onTestFinished }) => {
    serverConfig.origins = [mocks.server.url];
    serverConfig.locked = true;
    onTestFinished(() => {
      serverConfig.origins = [];
      serverConfig.locked = false;
    });
    const { container } = render(ServerSidebarEntry, { props: { serverId: 'remote' } });
    const icon = q(container, '[data-testid="server-icon"]') as HTMLAnchorElement;
    icon.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
    await vi.waitFor(() =>
      expect(document.querySelector('[data-testid="copy-server-link"]')).not.toBeNull()
    );
    expect(document.body.textContent).not.toContain('Remove server');
  });

  it('opens the remove-server confirmation for the selected server', async () => {
    const { container } = render(ServerSidebarEntry, {
      props: { serverId: 'remote' }
    });
    const icon = q(container, '[data-testid="server-icon"]') as HTMLAnchorElement;
    icon.dispatchEvent(
      new MouseEvent('contextmenu', {
        bubbles: true,
        cancelable: true,
        clientX: 24,
        clientY: 36
      })
    );
    await vi.waitFor(() => expect(document.body.textContent).toContain('Remove server'));

    const leave = Array.from(document.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === 'Remove server'
    );
    await expect.element(leave ?? null).toBeInTheDocument();
    leave!.click();

    expect(mocks.pushState).toHaveBeenCalledWith('', {
      modal: { type: 'removeServer', serverId: 'remote', spaceName: 'Loaded Remote' }
    });
  });

  it.each([
    ['signed in', true, 'server-sign-out'],
    ['signed out', false, 'server-log-in']
  ])('does not offer to remove the %s origin server', async (_state, authenticated, action) => {
    mocks.isOriginServer.mockReturnValue(true);
    mocks.store.isAuthenticated = authenticated;
    mocks.server.token = null;
    const { container } = render(ServerSidebarEntry, { props: { serverId: 'remote' } });
    q(container, '[data-testid="server-icon"]')?.dispatchEvent(
      new MouseEvent('contextmenu', { bubbles: true, cancelable: true })
    );

    await vi.waitFor(() => expect(q(document.body, `[data-testid="${action}"]`)).not.toBeNull());
    expect(
      Array.from(document.body.querySelectorAll('[role="menuitem"]')).some((item) =>
        item.textContent?.includes('Remove server')
      )
    ).toBe(false);
    expect(mocks.pushState).not.toHaveBeenCalled();
  });

  it.each([false, true])('opens one sign-out dialog with server support=%s', async (supported) => {
    mocks.store.serverInfo.supportsAllSessionsSignOut = supported;
    const { container } = render(ServerSidebarEntry, { props: { serverId: 'remote' } });
    q(container, '[data-testid="server-icon"]')?.dispatchEvent(
      new MouseEvent('contextmenu', { bubbles: true, cancelable: true })
    );
    await vi.waitFor(() =>
      expect(q(document.body, '[data-testid="server-sign-out"]')).not.toBeNull()
    );
    expect(q(document.body, '[data-testid="server-sign-out-all"]')).toBeNull();
    q(document.body, '[data-testid="server-sign-out"]')?.click();
    expect(mocks.pushState).toHaveBeenCalledWith('', {
      modal: { type: 'serverSignOut', serverId: 'remote' }
    });
    expect(mocks.signOutCurrentServer).not.toHaveBeenCalled();
    mocks.store.serverInfo.supportsAllSessionsSignOut = false;
  });

  it('signs out the active remote server and returns to its signed-out view', async () => {
    page.params.serverId = 'remote.example.com';
    const { container } = render(ServerSidebarEntry, { props: { serverId: 'remote' } });
    q(container, '[data-testid="server-icon"]')?.dispatchEvent(
      new MouseEvent('contextmenu', { bubbles: true, cancelable: true })
    );
    await vi.waitFor(() =>
      expect(q(document.body, '[data-testid="server-sign-out"]')).not.toBeNull()
    );
    const signOut = q(document.body, '[data-testid="server-sign-out"]');
    const removeServer = Array.from(document.body.querySelectorAll('[role="menuitem"]')).find(
      (item) => item.textContent?.includes('Remove server')
    );
    expect(signOut?.closest('.menu-section')).toBe(removeServer?.closest('.menu-section'));
    expect(signOut?.compareDocumentPosition(removeServer!)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    signOut?.click();
    await confirmSignOut();

    await vi.waitFor(() => {
      expect(mocks.signOutCurrentServer).toHaveBeenCalledWith('remote', undefined);
      expect(mocks.goto).toHaveBeenCalledWith('/chat/remote.example.com', { replaceState: true });
    });
    expect(mocks.hardRedirectAfterSignOut).not.toHaveBeenCalled();
  });

  it('keeps the dialog open and asks for sign-in when global logout is unauthorized', async () => {
    const { ServerLogoutRejectedError } = await import('@chatto/client/auth/signOut');
    mocks.store.serverInfo.supportsAllSessionsSignOut = true;
    mocks.signOutCurrentServer.mockRejectedValueOnce(new ServerLogoutRejectedError(401));
    const screen = render(ServerSignOutModal, { props: { serverId: 'remote', onclose: vi.fn() } });
    await screen.getByRole('radio', { name: 'All devices and apps' }).click();
    await screen.getByRole('button', { name: 'Sign out of server', exact: true }).click();
    await vi.waitFor(() =>
      expect(mocks.toastError).toHaveBeenCalledWith(
        'Sign in again to sign out other devices and apps.'
      )
    );
    expect(mocks.goto).not.toHaveBeenCalled();
    expect(mocks.hardRedirectAfterSignOut).not.toHaveBeenCalled();
    await expect.element(screen.getByRole('dialog')).toBeInTheDocument();
    mocks.store.serverInfo.supportsAllSessionsSignOut = false;
  });

  it('shows a localized sign-out failure when the server rejects the request', async () => {
    const { ServerLogoutRejectedError } = await import('@chatto/client/auth/signOut');
    mocks.signOutCurrentServer.mockRejectedValueOnce(new ServerLogoutRejectedError(503));
    const screen = render(ServerSignOutModal, { props: { serverId: 'remote', onclose: vi.fn() } });
    await screen.getByRole('button', { name: 'Sign out of server', exact: true }).click();
    await vi.waitFor(() =>
      expect(mocks.toastError).toHaveBeenCalledWith('Could not sign out of this server. Try again.')
    );
    expect(mocks.goto).not.toHaveBeenCalled();
    await expect.element(screen.getByRole('dialog')).toBeInTheDocument();
  });

  it('opens an inactive remote server after signing out of it', async () => {
    const { container } = render(ServerSidebarEntry, { props: { serverId: 'remote' } });
    q(container, '[data-testid="server-icon"]')?.dispatchEvent(
      new MouseEvent('contextmenu', { bubbles: true, cancelable: true })
    );
    await vi.waitFor(() =>
      expect(q(document.body, '[data-testid="server-sign-out"]')).not.toBeNull()
    );
    q(document.body, '[data-testid="server-sign-out"]')?.click();
    await confirmSignOut();

    await vi.waitFor(() =>
      expect(mocks.signOutCurrentServer).toHaveBeenCalledWith('remote', undefined)
    );
    expect(mocks.goto).toHaveBeenCalledWith('/chat/remote.example.com', { replaceState: true });
    expect(mocks.hardRedirectAfterSignOut).not.toHaveBeenCalled();
  });

  it('permits a later sign-out after the same remote server is logged in again', async () => {
    const { container } = render(ServerSidebarEntry, { props: { serverId: 'remote' } });
    const icon = q(container, '[data-testid="server-icon"]');
    const openSignOutMenu = async () => {
      icon?.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
      await vi.waitFor(() =>
        expect(q(document.body, '[data-testid="server-sign-out"]')).not.toBeNull()
      );
      q(document.body, '[data-testid="server-sign-out"]')?.click();
      await confirmSignOut();
    };

    await openSignOutMenu();
    await vi.waitFor(() => expect(mocks.signOutCurrentServer).toHaveBeenCalledOnce());
    await openSignOutMenu();
    await vi.waitFor(() => expect(mocks.signOutCurrentServer).toHaveBeenCalledTimes(2));
  });

  it('hard reloads to the root after origin sign-out from its menu', async () => {
    mocks.isOriginServer.mockReturnValue(true);
    mocks.signOutCurrentServer.mockResolvedValue({ kind: 'hard' });
    page.params.serverId = '-';
    const { container } = render(ServerSidebarEntry, { props: { serverId: 'remote' } });
    q(container, '[data-testid="server-icon"]')?.dispatchEvent(
      new MouseEvent('contextmenu', { bubbles: true, cancelable: true })
    );
    await vi.waitFor(() =>
      expect(q(document.body, '[data-testid="server-sign-out"]')).not.toBeNull()
    );
    q(document.body, '[data-testid="server-sign-out"]')?.click();
    await confirmSignOut();

    await vi.waitFor(() => {
      expect(mocks.signOutCurrentServer).toHaveBeenCalledWith('remote', undefined);
      expect(mocks.hardRedirectAfterSignOut).toHaveBeenCalledWith('/');
    });
    expect(mocks.goto).not.toHaveBeenCalled();
  });

  it('shows the server version and warns when the server is too old', async () => {
    mocks.store.serverInfo.version = '0.4.12';
    mocks.server.reauthRequiredAt = 123;
    mocks.showConnectionLostIcon = true;
    mocks.store.serverInfo.compatibility = {
      status: 'unsupported',
      reason: 'server-too-old'
    };
    const { container } = render(ServerSidebarEntry, {
      props: { serverId: 'remote' }
    });

    await expect
      .element(q(container, '[data-testid="server-sign-in-marker"]'))
      .not.toBeInTheDocument();

    const icon = q(container, '[data-testid="server-icon"]') as HTMLAnchorElement;
    expect(getComputedStyle(icon.firstElementChild!).opacity).toBe('0.3');
    expect(icon.parentElement!.children).toHaveLength(1);
    await expect
      .element(icon)
      .toHaveAttribute(
        'title',
        'Loaded Remote — This server must be upgraded to Chatto 0.5.0-beta.9 or newer before this app can connect.'
      );
    icon.dispatchEvent(
      new MouseEvent('contextmenu', {
        bubbles: true,
        cancelable: true,
        clientX: 24,
        clientY: 36
      })
    );

    await vi.waitFor(() =>
      expect(document.body.textContent).toContain(
        'This server must be upgraded to Chatto 0.5.0-beta.9 or newer before this app can connect.'
      )
    );
    expect(document.body.textContent).not.toContain('Version 0.4.12');

    const compatibilitySection = q(document.body, '[data-testid="server-compatibility-section"]');
    expect(compatibilitySection!.classList).toContain('text-sm');
    expect(compatibilitySection!.querySelector('.text-xs')).toBeNull();
    expect(compatibilitySection!.closest('.w-80')).not.toBeNull();
  });

  it('marks a rejected realtime protocol as incompatible even when the connection is down', async () => {
    mocks.realtimeUnsupported = true;
    mocks.showConnectionLostIcon = true;
    const { container } = render(ServerSidebarEntry, { props: { serverId: 'remote' } });
    const icon = q(container, '[data-testid="server-icon"]') as HTMLAnchorElement;
    await expect
      .element(icon)
      .toHaveAttribute(
        'aria-label',
        'Loaded Remote — This server does not support the realtime protocol used by this app.'
      );
    expect(getComputedStyle(icon.firstElementChild!).opacity).toBe('0.3');
    expect(icon.parentElement!.children).toHaveLength(1);
  });

  it('warns when the server version cannot establish compatibility', async () => {
    mocks.store.serverInfo.version = 'custom-build';
    mocks.store.serverInfo.compatibility = {
      status: 'unknown',
      reason: 'server-version-unknown'
    };
    const { container } = render(ServerSidebarEntry, {
      props: { serverId: 'remote' }
    });

    await expect
      .element(q(container, '[data-testid="server-sign-in-marker"]'))
      .not.toBeInTheDocument();

    const icon = q(container, '[data-testid="server-icon"]') as HTMLAnchorElement;
    expect(getComputedStyle(icon.firstElementChild!).opacity).toBe('1');
    await expect
      .element(icon)
      .toHaveAttribute(
        'title',
        'Loaded Remote — This app cannot determine compatibility from the server version.'
      );
    icon.dispatchEvent(
      new MouseEvent('contextmenu', {
        bubbles: true,
        cancelable: true,
        clientX: 24,
        clientY: 36
      })
    );

    await vi.waitFor(() =>
      expect(document.body.textContent).toContain(
        'This app cannot determine compatibility from the server version.'
      )
    );
    expect(document.body.textContent).not.toContain('Version custom-build');
  });

  it('explains limited support and disables server reads without the feature', async () => {
    mocks.store.serverInfo.limitedFeatures = ['threadViews'];
    mocks.store.serverInfo.version = '0.5.0-beta.9-custom';
    mocks.store.serverInfo.compatibility = { status: 'limited', reason: 'server-too-old' };
    const { container } = render(ServerSidebarEntry, { props: { serverId: 'remote' } });
    await expect
      .element(q(container, '[data-testid="server-sign-in-marker"]'))
      .not.toBeInTheDocument();
    const icon = q(container, '[data-testid="server-icon"]') as HTMLAnchorElement;
    expect(getComputedStyle(icon.firstElementChild!).opacity).toBe('1');
    icon.dispatchEvent(
      new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 24, clientY: 36 })
    );
    await vi.waitFor(() => expect(document.body.textContent).toContain('Older server version'));
    expect(document.body.textContent).not.toContain('Version 0.5.0-beta.9-custom');
    expect(document.body.textContent).not.toContain('upgrade to 0.5.0-beta.16 or newer');
    expect(
      document.body.querySelector('a[href="/chat/remote.example.com/info"]')?.textContent
    ).toContain('Server information');
    expect(document.body.textContent).not.toContain('before this app can connect');
    const markRead = [...document.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')].find(
      (item) => item.textContent?.includes('Mark as read')
    );
    expect(markRead).toBeDefined();
    expect(markRead!.disabled).toBe(true);
    markRead!.click();
    expect(mocks.markNavigationServerAsRead).not.toHaveBeenCalled();
  });

  it('does not warn while server discovery is still loading', async () => {
    mocks.store.serverInfo.loading = true;
    mocks.store.serverInfo.version = '';
    mocks.store.serverInfo.compatibility = {
      status: 'unknown',
      reason: 'server-version-unknown'
    };
    const { container } = render(ServerSidebarEntry, {
      props: { serverId: 'remote' }
    });

    await expect.element(q(container, '[data-testid="server-icon"]')).toBeInTheDocument();
    expect(q(container, '[data-testid="server-sign-in-marker"]')).toBeNull();
    expect((q(container, '[data-testid="server-icon"]') as HTMLAnchorElement).title).toBe(
      'Loaded Remote'
    );
  });

  it('shows an unreachable status instead of an unknown version and hides read actions', async () => {
    mocks.store.projection.viewer = null;
    mocks.store.serverInfo.version = '';
    mocks.store.serverInfo.compatibility = {
      status: 'unreachable',
      reason: 'unreachable'
    };
    mocks.showConnectionLostIcon = true;
    const { container } = render(ServerSidebarEntry, {
      props: { serverId: 'remote' }
    });

    const icon = q(container, '[data-testid="server-icon"]') as HTMLAnchorElement;
    await expect.element(icon).toHaveAttribute('title', 'Loaded Remote — Server unreachable');
    icon.dispatchEvent(
      new MouseEvent('contextmenu', {
        bubbles: true,
        cancelable: true,
        clientX: 24,
        clientY: 36
      })
    );

    await vi.waitFor(() => expect(document.body.textContent).toContain('Server unreachable'));
    expect(document.body.textContent).not.toContain('Version unknown');
    expect(document.body.querySelectorAll('[data-testid="server-problem-message"]')).toHaveLength(
      1
    );
    await expect
      .element(q(document.body, '[data-testid="server-problem-message"]'))
      .toHaveTextContent('Server unreachable');
    expect(document.body.textContent).not.toContain('Mark as read');
    expect(q(document.body, '[role="separator"]')).toBeNull();
  });

  it('renders an unauthenticated server without loading private sidebar state', async () => {
    mocks.store.isAuthenticated = false;
    mocks.store.serverInfo.iconUrl = 'https://remote.example.com/assets/server/logo.webp';

    const { container } = render(ServerSidebarEntry, {
      props: {
        serverId: 'remote'
      }
    });

    const icon = q(container, '[data-testid="server-icon"]');
    const image = q(container, '[data-testid="server-icon"] img');
    await expect.element(icon).toBeInTheDocument();
    await expect.element(icon).toHaveAttribute('href', '/chat/remote.example.com');
    await expect
      .element(image)
      .toHaveAttribute('src', 'https://remote.example.com/assets/server/logo.webp');
    expect(mocks.getAuthenticatedServerState).not.toHaveBeenCalled();
    expect(mocks.getViewerStateViaConnect).not.toHaveBeenCalled();
    expect(mocks.store.notifications.fetch).not.toHaveBeenCalled();
  });

  it('opens the server menu on right-click without starting sign-in for a signed-out icon', async () => {
    mocks.server.token = null;
    mocks.store.isAuthenticated = false;
    mocks.store.projection.viewer = null;

    const { container } = render(ServerSidebarEntry, {
      props: { serverId: 'remote' }
    });
    const icon = q(container, '[data-testid="server-icon"]') as HTMLAnchorElement;

    await expect.element(icon).toHaveAttribute('title', 'Loaded Remote needs sign-in');
    await expect.element(q(container, '[data-testid="server-sign-in-marker"]')).toBeInTheDocument();
    openServerMenu(icon);

    await vi.waitFor(() => {
      expect(document.body.textContent).toContain('Log in to server');
    });
    const logIn = q(document.body, '[data-testid="server-log-in"]');
    const removeServer = Array.from(document.body.querySelectorAll('[role="menuitem"]')).find(
      (item) => item.textContent?.includes('Remove server')
    );
    expect(logIn?.closest('.menu-section')).toBe(removeServer?.closest('.menu-section'));
    expect(logIn?.compareDocumentPosition(removeServer!)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    expect(mocks.startRemoteReauthentication).not.toHaveBeenCalled();
    expect(mocks.goto).not.toHaveBeenCalled();
  });

  it.each([
    ['signed out', null, null],
    ['needing reauthentication', 'expired-token', 123]
  ])(
    'opens a %s server on left-click without its menu or sign-in',
    async (_state, token, reauthRequiredAt) => {
      mocks.server.token = token;
      mocks.server.reauthRequiredAt = reauthRequiredAt;
      mocks.store.isAuthenticated = false;
      const { container } = render(ServerSidebarEntry, { props: { serverId: 'remote' } });
      const icon = q(container, '[data-testid="server-icon"]');
      await expect
        .element(q(container, '[data-testid="server-sign-in-marker"]'))
        .toBeInTheDocument();

      const click = clickServerIcon(icon);

      expect(click.defaultPrevented).toBe(false);
      await tick();
      expect(q(document.body, '[data-testid="server-log-in"]')).toBeNull();
      expect(mocks.startRemoteReauthentication).not.toHaveBeenCalled();
      expect(mocks.beginOriginReauthentication).not.toHaveBeenCalled();
    }
  );

  it('explains reauthentication before an unknown version or connection loss', async () => {
    mocks.server.reauthRequiredAt = 123;
    mocks.store.isAuthenticated = false;
    mocks.showConnectionLostIcon = true;
    mocks.store.serverInfo.compatibility = {
      status: 'unknown',
      reason: 'server-version-unknown'
    };

    const { container } = render(ServerSidebarEntry, {
      props: { serverId: 'remote' }
    });
    const icon = q(container, '[data-testid="server-icon"]');

    await expect.element(icon).toHaveAttribute('title', 'Loaded Remote needs sign-in');
    await expect.element(icon).toHaveAttribute('aria-label', 'Loaded Remote needs sign-in');
    const warning = q(container, '[data-testid="server-sign-in-marker"]');
    await expect.element(warning).toBeInTheDocument();
    const tile = icon!.getBoundingClientRect();
    const marker = warning!.getBoundingClientRect();
    expect(marker.top).toBe(tile.top - 4);
    expect(marker.left).toBe(tile.left - 4);
    expect(marker.width).toBe(20);
    expect(warning?.querySelector('[class~="icon-[uil--key-skeleton]"]')).not.toBeNull();
    expect(container.querySelectorAll('[data-testid="server-sign-in-marker"]')).toHaveLength(1);

    icon?.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
    await vi.waitFor(() =>
      expect(q(document.body, '[data-testid="server-problem-message"]')).not.toBeNull()
    );
    await expect
      .element(q(document.body, '[data-testid="server-problem-message"]'))
      .toHaveTextContent('Loaded Remote needs sign-in');
    expect(document.body.querySelectorAll('[data-testid="server-problem-message"]')).toHaveLength(
      1
    );
  });

  it('keeps a temporarily unreachable bearer server retryable without a sign-in marker', async () => {
    mocks.store.isAuthenticated = false;
    mocks.server.reauthRequiredAt = null;

    const { container } = render(ServerSidebarEntry, { props: { serverId: 'remote' } });
    const icon = q(container, '[data-testid="server-icon"]');
    await expect.element(icon).not.toHaveAttribute('title', 'Loaded Remote needs sign-in');
    await expect
      .element(q(container, '[data-testid="server-sign-in-marker"]'))
      .not.toBeInTheDocument();
  });

  it('links the pending origin to setup without a sign-in marker', async () => {
    mocks.server.token = null;
    mocks.isOriginServer.mockReturnValue(true);
    mocks.store.isAuthenticated = false;
    page.data.serverInfo = { setupRequired: true } as never;
    try {
      const { container } = render(ServerSidebarEntry, { props: { serverId: 'remote' } });
      const icon = q(container, 'a');
      await expect.element(icon).toHaveAttribute('href', '/setup');
      await expect
        .element(q(container, '[data-testid="server-sign-in-marker"]'))
        .not.toBeInTheDocument();
      expect(mocks.beginOriginReauthentication).not.toHaveBeenCalled();
    } finally {
      page.data.serverInfo = { setupRequired: false } as never;
    }
  });

  it('opens and retries a saved session on selection instead of opening sign-in', async () => {
    mocks.store.isAuthenticated = false;
    const { container } = render(ServerSidebarEntry, { props: { serverId: 'remote' } });
    const click = clickServerIcon(q(container, '[data-testid="server-icon"]'));
    expect(click.defaultPrevented).toBe(false);
    await vi.waitFor(() => expect(mocks.recoverServer).toHaveBeenCalledWith('remote'));
    expect(mocks.startRemoteReauthentication).not.toHaveBeenCalled();
    expect(mocks.beginOriginReauthentication).not.toHaveBeenCalled();
  });

  it('uses the origin sign-in flow only from the server menu', async () => {
    mocks.server.token = null;
    mocks.store.isAuthenticated = false;
    mocks.isOriginServer.mockReturnValue(true);

    const { container } = render(ServerSidebarEntry, {
      props: { serverId: 'remote' }
    });
    openServerMenu(q(container, '[data-testid="server-icon"]'));
    expect(mocks.beginOriginReauthentication).not.toHaveBeenCalled();
    await vi.waitFor(() =>
      expect(q(document.body, '[data-testid="server-log-in"]')).not.toBeNull()
    );
    q(document.body, '[data-testid="server-log-in"]')?.click();

    await vi.waitFor(() => {
      expect(mocks.beginOriginReauthentication).toHaveBeenCalledWith('/chat/-');
      expect(mocks.startRemoteReauthentication).not.toHaveBeenCalled();
    });
  });

  it('does not start a second sign-in while the first attempt is pending', async () => {
    mocks.server.token = null;
    mocks.store.isAuthenticated = false;
    let finishSignIn: () => void = () => {};
    mocks.startRemoteReauthentication.mockReturnValueOnce(
      new Promise<void>((resolve) => (finishSignIn = resolve))
    );

    const { container } = render(ServerSidebarEntry, {
      props: { serverId: 'remote' }
    });
    const icon = q(container, '[data-testid="server-icon"]');
    openServerMenu(icon);
    await vi.waitFor(() =>
      expect(q(document.body, '[data-testid="server-log-in"]')).not.toBeNull()
    );
    q(document.body, '[data-testid="server-log-in"]')?.click();
    openServerMenu(icon);
    await vi.waitFor(() =>
      expect(q(document.body, '[data-testid="server-log-in"]')).not.toBeNull()
    );
    q(document.body, '[data-testid="server-log-in"]')?.click();

    await vi.waitFor(() => {
      expect(mocks.startRemoteReauthentication).toHaveBeenCalledOnce();
    });
    // Sign-in state is shared by all controls, so finish this attempt.
    finishSignIn();
    await vi.waitFor(() => expect(isRemoteSignInPending('remote')).toBe(false));
  });

  it('shows an error and permits retry after sign-in fails', async () => {
    mocks.server.token = null;
    mocks.store.isAuthenticated = false;
    mocks.startRemoteReauthentication
      .mockRejectedValueOnce(new Error('discovery failed'))
      .mockResolvedValueOnce(undefined);

    const { container } = render(ServerSidebarEntry, {
      props: { serverId: 'remote' }
    });
    const icon = q(container, '[data-testid="server-icon"]');
    openServerMenu(icon);
    await vi.waitFor(() =>
      expect(q(document.body, '[data-testid="server-log-in"]')).not.toBeNull()
    );
    q(document.body, '[data-testid="server-log-in"]')?.click();
    await vi.waitFor(() => expect(mocks.toastError).toHaveBeenCalledOnce());

    openServerMenu(icon);
    await vi.waitFor(() =>
      expect(q(document.body, '[data-testid="server-log-in"]')).not.toBeNull()
    );
    q(document.body, '[data-testid="server-log-in"]')?.click();
    await vi.waitFor(() => {
      expect(mocks.startRemoteReauthentication).toHaveBeenCalledTimes(2);
    });
  });

  it('permits another explicit login after a completed attempt', async () => {
    mocks.server.token = null;
    mocks.store.isAuthenticated = false;
    const { container } = render(ServerSidebarEntry, { props: { serverId: 'remote' } });
    const icon = q(container, '[data-testid="server-icon"]');

    openServerMenu(icon);
    await vi.waitFor(() =>
      expect(q(document.body, '[data-testid="server-log-in"]')).not.toBeNull()
    );
    q(document.body, '[data-testid="server-log-in"]')?.click();
    await vi.waitFor(() => expect(mocks.startRemoteReauthentication).toHaveBeenCalledOnce());

    openServerMenu(icon);
    await vi.waitFor(() =>
      expect(q(document.body, '[data-testid="server-log-in"]')).not.toBeNull()
    );
    q(document.body, '[data-testid="server-log-in"]')?.click();
    await vi.waitFor(() => expect(mocks.startRemoteReauthentication).toHaveBeenCalledTimes(2));
  });

  it('keeps a disconnected server in the gutter with its connection explanation', async () => {
    mocks.store.projection.viewer = null;
    mocks.showConnectionLostIcon = true;

    const { container } = render(ServerSidebarEntry, {
      props: {
        serverId: 'remote'
      }
    });

    const icon = q(container, '[data-testid="server-icon"]');
    await expect.element(icon).toBeInTheDocument();
    await expect.element(icon).toHaveAttribute('title', 'Loaded Remote — Connection unavailable');
    await expect
      .element(q(container, '[data-testid="server-sign-in-marker"]'))
      .not.toBeInTheDocument();
    expect(container.textContent).toContain('L');
  });

  it('fades an older server when it loses its connection', async () => {
    mocks.store.serverInfo.compatibility = { status: 'limited', reason: 'server-too-old' };
    mocks.showConnectionLostIcon = true;

    const { container } = render(ServerSidebarEntry, { props: { serverId: 'remote' } });
    const icon = q(container, '[data-testid="server-icon"]');

    await expect.element(icon).toHaveAttribute('title', 'Loaded Remote — Connection unavailable');
    expect(getComputedStyle(icon!.firstElementChild!).opacity).toBe('0.3');
    expect(icon!.parentElement!.children).toHaveLength(1);

    icon?.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
    await vi.waitFor(() =>
      expect(q(document.body, '[data-testid="server-problem-message"]')).not.toBeNull()
    );
    await expect
      .element(q(document.body, '[data-testid="server-problem-message"]'))
      .toHaveTextContent('Connection unavailable');
  });

  it('updates an open menu when the connection fails and recovers', async () => {
    const { container } = render(ServerSidebarEntry, { props: { serverId: 'remote' } });
    const icon = q(container, '[data-testid="server-icon"]');

    icon?.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
    await vi.waitFor(() => expect(q(document.body, '[data-testid="server-name"]')).not.toBeNull());
    expect(q(document.body, '[data-testid="server-problem-message"]')).toBeNull();

    connectionLostServers.add('remote');
    await vi.waitFor(() =>
      expect(q(document.body, '[data-testid="server-problem-message"]')).not.toBeNull()
    );
    await expect
      .element(q(document.body, '[data-testid="server-problem-message"]'))
      .toHaveTextContent('Connection unavailable');
    await expect.element(icon).toHaveAttribute('title', 'Loaded Remote — Connection unavailable');

    connectionLostServers.delete('remote');
    await vi.waitFor(() =>
      expect(q(document.body, '[data-testid="server-problem-message"]')).toBeNull()
    );
    await expect
      .element(q(container, '[data-testid="server-sign-in-marker"]'))
      .not.toBeInTheDocument();
    await expect.element(icon).toHaveAttribute('title', 'Loaded Remote');
  });

  it('shows the connection warning in the touch sheet', async () => {
    vi.useFakeTimers();
    try {
      mocks.showConnectionLostIcon = true;
      const { container } = render(ServerSidebarEntry, { props: { serverId: 'remote' } });
      const icon = q(container, '[data-testid="server-icon"]') as HTMLAnchorElement;

      icon.dispatchEvent(
        new PointerEvent('pointerdown', {
          bubbles: true,
          pointerId: 1,
          pointerType: 'touch',
          isPrimary: true,
          clientX: 20,
          clientY: 30
        })
      );
      await vi.advanceTimersByTimeAsync(500);

      await expect.element(q(document.body, 'dialog.bottom-sheet')).toBeInTheDocument();
      await expect
        .element(q(document.body, '[data-testid="server-problem-message"]'))
        .toHaveTextContent('Connection unavailable');
    } finally {
      vi.useRealTimers();
    }
  });

  it('renders projected private server branding without sidebar bootstrap reads', async () => {
    mocks.store.serverInfo.iconUrl = 'https://remote.example.com/assets/server/public-logo.webp';

    const { container } = render(ServerSidebarEntry, {
      props: {
        serverId: 'remote'
      }
    });

    const icon = q(container, '[data-testid="server-icon"]');
    const image = q(container, '[data-testid="server-icon"] img');
    await expect.element(icon).toBeInTheDocument();
    await expect.element(icon).toHaveAttribute('title', 'Loaded Remote');
    await expect
      .element(image)
      .toHaveAttribute('src', 'https://remote.example.com/assets/server/public-logo.webp');
    expect(mocks.store.notifications.fetch).not.toHaveBeenCalled();
    expect(mocks.getAuthenticatedServerState).not.toHaveBeenCalled();
    expect(mocks.getViewerStateViaConnect).not.toHaveBeenCalled();
    expect(mocks.listRooms).not.toHaveBeenCalled();
  });

  it('uses an already-hydrated projection without a loading state', async () => {
    const { container } = render(ServerSidebarEntry, {
      props: {
        serverId: 'remote'
      }
    });

    const icon = q(container, '[data-testid="server-icon"]');
    await expect.element(icon).toBeInTheDocument();
    await expect.element(icon).toHaveAttribute('title', 'Loaded Remote');
    expect(mocks.store.notifications.fetch).not.toHaveBeenCalled();
    expect(consoleWarnSpy).not.toHaveBeenCalled();
  });

  it('reveals the target room before navigating from a server notification indicator', async () => {
    const notification = {
      id: 'mention-1',
      signalKind: NotificationSignalKind.DIRECT_MENTION,
      targetSupported: true,
      room: { id: 'room-1', name: 'general' },
      eventId: 'event-1',
      threadRootId: 'thread-1'
    };
    mocks.store.serverIndicator.mockReturnValue('notification');
    mocks.store.notifications.unreadNotificationCount = 1;
    mocks.store.notifications.importantUnreadNotificationCount = 1;
    mocks.store.notifications.getNonDMNotification.mockReturnValue(notification);
    mocks.notificationPath.mockReturnValue('/chat/remote.example.com/room-1/thread-1');

    const { container } = render(ServerSidebarEntry, {
      props: {
        serverId: 'remote'
      }
    });

    const badge = q(container, '[data-testid="server-notification-badge"]');
    await expect.element(badge).toBeInTheDocument();
    await expect.element(badge).toHaveClass('bg-attention');
    const tile = q(container, '[data-testid="server-icon"]');
    // The badge overlaps the tile's top-end corner.
    const badgeRect = badge!.getBoundingClientRect();
    const tileRect = tile!.getBoundingClientRect();
    expect(badgeRect.top).toBeLessThan(tileRect.top + tileRect.height / 2);
    expect(badgeRect.right).toBeGreaterThan(tileRect.left + tileRect.width / 2);
    (badge?.closest('button') as HTMLButtonElement).click();

    await vi.waitFor(() => {
      expect(mocks.appUi.disableRoomCallWideFor).toHaveBeenCalledWith('remote', 'room-1');
      expect(mocks.appUi.disableRoomCallWideFor.mock.invocationCallOrder[0]).toBeLessThan(
        mocks.goto.mock.invocationCallOrder[0]
      );
      expect(mocks.store.pendingHighlights.set).toHaveBeenCalledWith(
        'room-1',
        'thread-1',
        'event-1',
        'mention-1'
      );
      expect(mocks.store.notifications.markRead).not.toHaveBeenCalled();
      expect(mocks.goto).toHaveBeenCalledWith('/chat/remote.example.com/room-1/thread-1');
    });
  });

  it('opens notifications instead of navigating an unsupported future target', async () => {
    mocks.store.serverIndicator.mockReturnValue('notification');
    mocks.store.notifications.unreadNotificationCount = 1;
    mocks.store.notifications.importantUnreadNotificationCount = 1;
    mocks.store.notifications.getNonDMNotification.mockReturnValue({
      id: 'future-target',
      signalKind: NotificationSignalKind.UNSUPPORTED,
      targetSupported: false,
      createdAt: new Date().toISOString(),
      actor: null
    });

    const { container } = render(ServerSidebarEntry, {
      props: {
        serverId: 'remote'
      }
    });

    const badge = q(container, '[data-testid="server-notification-badge"]');
    (badge?.closest('button') as HTMLButtonElement).click();

    await vi.waitFor(() => {
      expect(mocks.goto).toHaveBeenCalledWith('/chat/notifications');
    });
    expect(mocks.appUi.disableRoomCallWideFor).not.toHaveBeenCalled();
  });

  it('uses a neutral server badge when only ambient notifications are unread', async () => {
    mocks.store.serverIndicator.mockReturnValue('notification');
    mocks.store.notifications.unreadNotificationCount = 2;
    mocks.store.notifications.importantUnreadNotificationCount = 0;

    const { container } = render(ServerSidebarEntry, {
      props: {
        serverId: 'remote'
      }
    });

    const badge = q(container, '[data-testid="server-notification-badge"]');
    await expect.element(badge).toHaveClass('bg-text');
    await expect.element(badge).not.toHaveClass('bg-attention');
  });
});

/** The menu opens shallow routing; mount its dialog to exercise confirmation. */
async function confirmSignOut() {
  const view = render(ServerSignOutModal, { serverId: 'remote', onclose: vi.fn() });
  await view.getByRole('button', { name: 'Sign out of server', exact: true }).click();
  await tick();
  view.unmount();
}
