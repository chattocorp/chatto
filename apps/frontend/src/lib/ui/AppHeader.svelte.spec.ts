import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import AppHeader from './AppHeader.svelte';
import AppHeaderTestHarness from './AppHeaderTestHarness.svelte';
import { createTestServerScope } from '$lib/test-utils/serverScope.svelte';
import type { ServerStateStore } from '@chatto/client/server/store';
import { cdp, page } from 'vitest/browser';
import '../../app.css';
import { desktopUpdates } from '$lib/desktop/updates.svelte';

const { mocks } = vi.hoisted(() => ({
  mocks: {
    servers: [] as Array<{ id: string }>,
    activeServer: '',
    routeId: '/login',
    callStore: null as ServerStateStore | null,
    activeStore: undefined as
      | {
          serverInfo: { motd: string };
          currentUser: { user: { id: string } | null };
          voiceCall: { connected: boolean };
          attention: {
            counts: {
              unreadNotificationCount: number;
              importantUnreadNotificationCount: number;
            };
          };
        }
      | undefined,
    authenticated: {} as Record<string, boolean>,
    connections: {} as Record<
      string,
      { status: string; showConnectionLostIcon: boolean; showConnectionLostBanner: boolean }
    >,
    getStore: vi.fn(),
    pushState: vi.fn(),
    toggleSidebar: vi.fn(),
    openQuickSwitcher: vi.fn()
  }
}));

// The store mock also carries the frontend UI state of its server.
vi.mock(
  '$lib/state/servers/serverUi',
  async () => (await import('$lib/test-utils/serverUiMock')).serverUiIsStore
);

vi.mock('$lib/client', async () => ({
  ...(await import('$lib/test-utils/clientMock')).clientMockDefaults,
  serverRegistry: {
    get servers() {
      return mocks.servers;
    },
    get originServer() {
      return undefined;
    },
    isAuthenticated: (id: string) => mocks.authenticated[id] === true,
    isOriginServer: () => false,
    getServer: (id: string) =>
      mocks.servers.find((server) => server.id === id)
        ? { id, url: `https://${id}.example.com` }
        : undefined,
    getStore: mocks.getStore,
    tryGetStore: (id: string) =>
      id === mocks.callStore?.serverId
        ? mocks.callStore
        : id === mocks.activeServer
          ? mocks.activeStore
          : undefined
  },
  serverConnectionManager: {
    getClient: (id: string) =>
      mocks.connections[id] ?? {
        status: 'connected',
        showConnectionLostIcon: false,
        showConnectionLostBanner: false
      }
  }
}));

vi.mock('$lib/serverCatalogue', () => ({
  firstAuthenticatedServerId: () =>
    mocks.servers.find((server) => mocks.authenticated[server.id])?.id
}));

vi.mock('$app/state', () => ({
  page: {
    route: {
      get id() {
        return mocks.routeId;
      }
    }
  }
}));

vi.mock('$app/navigation', () => ({ pushState: mocks.pushState, goto: vi.fn() }));
vi.mock('$app/paths', async (importOriginal) => ({
  ...(await importOriginal<typeof import('$app/paths')>()),
  resolve: (path: string, params?: Record<string, string>) =>
    params?.serverId ? path.replace('[serverId]', params.serverId) : path
}));
vi.mock('$app/env', () => ({ version: '0.5.0-dev+f7b4e515c998' }));
vi.mock('$lib/state/activeServer.svelte', () => ({
  getActiveServer: () => mocks.activeServer
}));
vi.mock('$lib/state/globals.svelte', () => ({
  sidebarNav: {
    isOpen: false,
    toggle: mocks.toggleSidebar
  },
  quickSwitcher: {
    open: mocks.openQuickSwitcher
  }
}));
describe('AppHeader', () => {
  it('updates native window button alignment on page zoom and stops on unmount', async () => {
    const minimumHeaderHeight = vi.fn(() => Number.NaN);
    const alignToHeader = vi.fn();
    vi.stubGlobal('chattoDesktop', { windowButtons: { minimumHeaderHeight, alignToHeader } });
    const { container, unmount } = await render(AppHeader);
    const header = container.querySelector('header')!;
    try {
      await vi.waitFor(() => expect(minimumHeaderHeight).toHaveBeenCalled());
      expect(alignToHeader).not.toHaveBeenCalled();

      minimumHeaderHeight.mockReturnValue(22);
      window.dispatchEvent(new Event('resize'));
      expect(alignToHeader).toHaveBeenLastCalledWith(header.getBoundingClientRect().height);

      minimumHeaderHeight.mockReturnValue(44);
      window.dispatchEvent(new Event('resize'));
      expect(header.style.getPropertyValue('--app-header-native-min-height')).toBe('44px');
      expect(alignToHeader).toHaveBeenCalledTimes(2);
    } finally {
      await unmount();
      vi.unstubAllGlobals();
    }

    window.dispatchEvent(new Event('resize'));
    expect(alignToHeader).toHaveBeenCalledTimes(2);
  });

  it.each([320, 375, 420, 1280])(
    'keeps the other server call accessible at %i pixels',
    async (width) => {
      const leave = vi.fn();
      const call = createTestServerScope({
        serverId: 'call-server',
        store: {
          voiceCall: { connected: true, roomId: 'room-1', isMuted: true, participants: [], leave },
          serverInfo: { name: 'Call Server', iconUrl: null },
          navigation: { rooms: [] },
          attention: { counts: { unreadNotificationCount: 0, importantUnreadNotificationCount: 0 } }
        }
      });
      mocks.activeServer = 'other-server';
      mocks.servers = [{ id: 'other-server' }, { id: 'call-server' }];
      mocks.callStore = call.scope.store;
      await page.viewport(width, 480);
      try {
        const { container, getByRole } = await render(AppHeaderTestHarness);
        const header = container.querySelector('header')!;
        const bounds = header.getBoundingClientRect();
        const controls = header.querySelector('[data-testid="app-header-call-card"]')!;
        expect(controls).not.toBeNull();
        // With several registered servers, the room button names the call's server.
        expect(
          controls.querySelector('[data-testid="app-header-call-link"]')!.getAttribute('aria-label')
        ).toBe('Open Current call on Call Server');
        for (const button of controls.querySelectorAll('button')) {
          const rect = button.getBoundingClientRect();
          expect(rect.width).toBeGreaterThanOrEqual(28);
          expect(rect.height).toBeGreaterThanOrEqual(30);
          expect(rect.left).toBeGreaterThanOrEqual(bounds.left);
          expect(rect.right).toBeLessThanOrEqual(bounds.right);
          expect(rect.top).toBeGreaterThanOrEqual(bounds.top);
          expect(rect.bottom).toBeLessThanOrEqual(bounds.bottom);
        }
        expect(getComputedStyle(header.firstElementChild!).gap).toBe('12px');
        if (width >= 420) {
          expect(header.scrollWidth).toBeLessThanOrEqual(header.clientWidth);
        } else {
          // With Help beside About, narrow screens use the header's scroll fallback.
          // Preserve navigation spacing and the call controls' minimum target sizes.
          const about = header.querySelector<HTMLButtonElement>('button[title="About Chatto"]')!;
          const help = header.querySelector<HTMLAnchorElement>('a[href="/help"]')!;
          help.scrollIntoView({ block: 'nearest', inline: 'nearest' });
          expect(about.getBoundingClientRect().left).toBeGreaterThanOrEqual(bounds.left);
          expect(help.getBoundingClientRect().right).toBeLessThanOrEqual(bounds.right);
          expect(help.getBoundingClientRect().left).toBeGreaterThan(
            about.getBoundingClientRect().left
          );
          expect(about.getBoundingClientRect().right).toBeLessThanOrEqual(bounds.right);
        }
        await getByRole('button', { name: 'Leave call', exact: true }).click();
        expect(leave).toHaveBeenCalledOnce();
      } finally {
        mocks.callStore = null;
        await page.viewport(1280, 720);
      }
    }
  );
  it('shows an update-ready link only while a host update is ready', async () => {
    const { getByRole } = await render(AppHeader);
    await expect.element(getByRole('link', { name: 'Update ready' })).not.toBeInTheDocument();
    desktopUpdates.status = {
      revision: 1,
      version: '0.5.0',
      status: 'ready',
      busy: false,
      progress: null,
      availableVersion: '0.6.0',
      automatic: true,
      channel: 'stable'
    };
    await expect
      .element(getByRole('link', { name: 'Update ready' }))
      .toHaveAttribute('href', '/chat/preferences/desktop');
    desktopUpdates.status = null;
    await expect.element(getByRole('link', { name: 'Update ready' })).not.toBeInTheDocument();
  });
  it('keeps the current server when opening cross-server notifications', async () => {
    mocks.activeServer = 'remote';
    mocks.servers = [{ id: 'remote' }];
    mocks.authenticated = { remote: true };
    const { container } = await render(AppHeader);
    expect(
      container.querySelector('a[href="/chat/remote.example.com/notifications"]')
    ).not.toBeNull();
    mocks.activeServer = '';
  });

  describe('connection warning', () => {
    const signedInStore = {
      serverInfo: { motd: '' },
      currentUser: { user: { id: 'viewer' } },
      voiceCall: { connected: false },
      attention: { counts: { unreadNotificationCount: 0, importantUnreadNotificationCount: 0 } }
    };

    async function renderWithConnection(connection: (typeof mocks.connections)[string]) {
      mocks.activeServer = 'remote';
      mocks.servers = [{ id: 'remote' }];
      mocks.activeStore = signedInStore;
      mocks.connections = { remote: connection };
      return render(AppHeader);
    }

    it('shows no warning while the active server connection is healthy', async () => {
      const { container } = await renderWithConnection({
        status: 'connected',
        showConnectionLostIcon: false,
        showConnectionLostBanner: false
      });
      expect(container.querySelector('[role="img"]')).toBeNull();
    });

    it('warns when the realtime connection of the active server failed', async () => {
      const { getByRole } = await renderWithConnection({
        status: 'disconnected',
        showConnectionLostIcon: true,
        showConnectionLostBanner: false
      });
      const warning = getByRole('img', { name: 'Real-time updates paused. Reconnecting...' });
      await expect.element(warning).toHaveClass('animate-pulse');
    });

    it('warns urgently when API requests fail while realtime stays connected', async () => {
      const { getByRole } = await renderWithConnection({
        status: 'connected',
        showConnectionLostIcon: true,
        showConnectionLostBanner: true
      });
      const warning = getByRole('img', { name: 'Connection unavailable' });
      await expect.element(warning).toHaveClass('text-warning');
    });

    it('shows no warning for a server without a signed-in user', async () => {
      mocks.activeServer = 'remote';
      mocks.servers = [{ id: 'remote' }];
      mocks.activeStore = { ...signedInStore, currentUser: { user: null } };
      mocks.connections = {
        remote: {
          status: 'disconnected',
          showConnectionLostIcon: true,
          showConnectionLostBanner: true
        }
      };
      const { container } = await render(AppHeader);
      expect(container.querySelector('[role="img"]')).toBeNull();
    });
  });

  it('keeps global notifications available when the origin is signed out', async () => {
    mocks.activeServer = 'origin';
    mocks.servers = [{ id: 'origin' }, { id: 'remote' }];
    mocks.authenticated = { remote: true };
    const { container } = await render(AppHeader);
    expect(container.querySelector('a[href="/chat/notifications"]')).not.toBeNull();
  });
  it('hides on mobile with the keyboard and returns when it closes', async () => {
    await cdp().send('Emulation.setTouchEmulationEnabled', { enabled: true });
    await page.viewport(390, 800);
    const { getByRole, container } = await render(AppHeader);
    const header = container.querySelector('header')!;
    const height = header.getBoundingClientRect().height;
    expect(height).toBeGreaterThan(0);
    try {
      document.body.setAttribute('data-keyboard-open', '');
      expect(header.getBoundingClientRect().height).toBe(0);
      await page.viewport(1024, 800);
      await expect.element(getByRole('banner')).toBeVisible();
      await page.viewport(390, 800);
      document.body.removeAttribute('data-keyboard-open');
      await expect.element(getByRole('banner')).toBeVisible();
      expect(header.getBoundingClientRect().height).toBe(height);
    } finally {
      await cdp().send('Emulation.setTouchEmulationEnabled', { enabled: false });
      document.body.removeAttribute('data-keyboard-open');
      await page.viewport(1280, 720);
    }
  });

  beforeEach(() => {
    mocks.servers = [];
    mocks.routeId = '/login';
    mocks.activeServer = '';
    mocks.activeStore = undefined;
    mocks.authenticated = {};
    mocks.connections = {};
    mocks.getStore.mockReset();
    mocks.pushState.mockReset();
  });

  it.each([
    [false, false, '/login', false, false],
    [false, false, '/help', true, false],
    [false, false, '/chat/preferences/appearance', true, false],
    [false, true, '/chat/[serverId]', true, true],
    [true, false, '/login', true, true]
  ] as const)(
    'shows the available controls with gutter=%s, signedIn=%s on %s',
    async (gutter, signedIn, route, sidebar, chat) => {
      mocks.authenticated = { origin: signedIn };
      mocks.servers = [{ id: 'origin' }];
      mocks.activeServer = 'origin';
      mocks.routeId = route;
      const { container } = await render(AppHeader, { gutterEnabled: gutter });
      const has = (selector: string) => container.querySelector(selector) !== null;
      expect(has('button[aria-expanded]')).toBe(sidebar);
      expect(has('a[href$="/notifications"]')).toBe(chat);
      expect(has('button[aria-label="Open quick switcher"]')).toBe(chat);
      expect(has('a[href="/help"]')).toBe(true);
      if (!signedIn) expect(has('a[href="/chat/preferences"]')).toBe(true);
    }
  );

  it('hides notifications when no servers are registered', async () => {
    const { container } = await render(AppHeader);

    expect(container.querySelector('a[href="/chat/notifications"]')).toBeNull();
    expect(container.querySelector('a[href="/chat/preferences"]')).not.toBeNull();
  });

  it('shows notifications when a server is registered', async () => {
    mocks.servers = [{ id: 'remote' }];
    mocks.getStore.mockReturnValue({
      attention: { counts: { unreadNotificationCount: 0 } }
    });

    const { container } = await render(AppHeader);

    expect(container.querySelector('a[href="/chat/notifications"]')).not.toBeNull();
    expect(container.querySelector('a[href="/chat/preferences"]')).not.toBeNull();
  });

  it('treats a server without a store as having no unread notifications', async () => {
    mocks.servers = [{ id: 'remote' }];

    const { container } = await render(AppHeader);

    expect(container.querySelector('a[href="/chat/notifications"]')).not.toBeNull();
    expect(container.querySelector('[data-testid="notifications-unread-dot"]')).toBeNull();
  });

  it.each(['ctrlKey', 'metaKey'] as const)('opens Settings with %s and comma', async (modifier) => {
    const { container } = await render(AppHeader);
    const link = container.querySelector<HTMLAnchorElement>('a[href="/chat/preferences"]')!;
    const activate = vi.fn((event: Event) => event.preventDefault());
    link.addEventListener('click', activate);
    window.dispatchEvent(
      new KeyboardEvent('keydown', { key: ',', [modifier]: true, cancelable: true })
    );
    expect(activate).toHaveBeenCalledOnce();
  });

  it('opens the canonical Settings entry point for the active authenticated server', async () => {
    mocks.servers = [{ id: 'remote' }];
    mocks.activeServer = 'remote';
    mocks.authenticated = { remote: true };
    mocks.getStore.mockReturnValue({
      attention: { counts: { unreadNotificationCount: 0 } }
    });

    const { container } = await render(AppHeader);

    expect(container.querySelector('a[href="/chat/remote.example.com/settings"]')).not.toBeNull();
    expect(container.querySelector('a[href="/chat/preferences"]')).toBeNull();
  });

  it('opens the About Chatto dialog from the info button', async () => {
    const { container } = await render(AppHeader);

    (container.querySelector('button[aria-label="About Chatto"]') as HTMLButtonElement).click();

    expect(mocks.pushState).toHaveBeenCalledWith('', { modal: { type: 'aboutChatto' } });
  });

  it.each([
    [390, false],
    [1280, true]
  ])('shows the client version at %i pixels: %s', async (width, visible) => {
    await page.viewport(width, 800);
    try {
      const { getByTestId } = await render(AppHeader);
      const label = getByTestId('app-header-version');
      await expect.element(label).toMatchTextContent('v0.5.0-dev+f7b4e515c998');
      if (visible) await expect.element(label).toBeVisible();
      else await expect.element(label).not.toBeVisible();
    } finally {
      await page.viewport(1280, 720);
    }
  });

  it.each([320, 390, 1280])(
    'keeps the header height and truncates the MOTD at %i pixels',
    async (width) => {
      mocks.servers = [{ id: 'remote' }];
      mocks.activeServer = 'remote';
      const motd =
        '**Chatto HQ** · https://chatto.run ' + 'Server news. '.repeat(30) + '\n\nSecond paragraph';
      await page.viewport(width, 800);
      try {
        const empty = await render(AppHeader);
        const emptyHeight = empty.container.querySelector('header')!.getBoundingClientRect().height;
        await empty.unmount();
        mocks.activeStore = {
          serverInfo: { motd },
          currentUser: { user: null },
          voiceCall: { connected: false },
          attention: {
            counts: { unreadNotificationCount: 0, importantUnreadNotificationCount: 0 }
          }
        };
        const { container, getByRole } = await render(AppHeader);
        const header = container.querySelector('header')!;
        await expect.element(getByRole('link', { name: 'https://chatto.run' })).toBeVisible();
        expect(header.getBoundingClientRect().height).toBe(emptyHeight);
        const headerBounds = header.getBoundingClientRect();
        expect(header.scrollWidth).toBeLessThanOrEqual(header.clientWidth);
        const about = container.querySelector<HTMLButtonElement>(
          'button[aria-label="About Chatto"]'
        )!;
        expect(about.textContent?.trim()).toBe('');
        expect(about.getBoundingClientRect().width).toBe(44);
        expect(about.getBoundingClientRect().height).toBe(44);
        for (const control of header.querySelectorAll<HTMLElement>('.app-header-icon')) {
          const bounds = control.getBoundingClientRect();
          expect(bounds.left).toBeGreaterThanOrEqual(headerBounds.left);
          expect(bounds.right).toBeLessThanOrEqual(headerBounds.right);
        }
        const preview = container.querySelector<HTMLElement>('[data-testid="motd-preview"]')!;
        expect(preview.textContent).not.toContain('Second paragraph');
        expect(preview.scrollWidth).toBeGreaterThan(preview.clientWidth);
        expect(getComputedStyle(preview).textOverflow).toBe('ellipsis');
        await getByRole('button', { name: 'Message of the day' }).click({
          position: { x: 4, y: 4 }
        });
        expect(mocks.pushState).toHaveBeenCalledWith('', {
          modal: { type: 'motd', motd, serverId: 'remote' }
        });
      } finally {
        await page.viewport(1280, 720);
      }
    }
  );
});
