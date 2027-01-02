import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { createTestServerScope, type TestServerScope } from '$lib/test-utils/serverScope.svelte';
import maturity from '$lib/featureMaturity.json';
import { SvelteMap } from 'svelte/reactivity';

// Keep this test independent of product promotions in the real catalog.
const original = { ...maturity };
beforeAll(() => {
  Object.assign(maturity, {
    botAccounts: 'experimental',
    backgroundJobs: 'deprecated',
    customEmoji: 'beta',
    neighbors: 'stable'
  });
});
afterAll(() => {
  Object.assign(maturity, original);
});

vi.mock('$lib/state/servers/shieldMode', () => ({ useShieldMode: () => ({ open: vi.fn() }) }));

vi.mock('$lib/navigation', () => ({
  serverIdToSegment: (serverId: string) => serverId,
  segmentToServerId: (segment: string) => segment
}));

vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);
import Overview from './+page.svelte';
import { desktopUpdates } from '$lib/desktop/updates.svelte';

let scope: TestServerScope;
const mode = new SvelteMap<string, boolean>();

beforeEach(() => {
  mode.clear();
  desktopUpdates.status = null;
  scope = createTestServerScope({
    serverId: 'remote.example.com',
    store: {
      projection: {
        get viewer() {
          return mode.has('available')
            ? { privilegedMode: { available: mode.get('available'), active: mode.get('active') } }
            : undefined;
        }
      }
    }
  });
});

describe('settings Overview', () => {
  it('groups links and updates server pages when effective permissions change', async () => {
    const view = await render(Overview);
    expect(view.container.querySelectorAll('h2')).toHaveLength(3);
    for (const link of view.container.querySelectorAll('nav a')) {
      const description = document.getElementById(link.getAttribute('aria-describedby')!);
      expect(description?.textContent?.trim()).toBeTruthy();
    }
    await expect
      .element(view.getByRole('link', { name: 'Appearance' }))
      .toHaveAttribute('href', '/chat/remote.example.com/settings/appearance');
    await expect
      .element(view.getByRole('link', { name: 'Account', exact: true }))
      .toHaveAttribute('href', '/chat/remote.example.com/settings/account');
    await expect
      .element(view.getByRole('link', { name: 'Bots', exact: true }))
      .toHaveAccessibleDescription(/Experimental/);
    await expect
      .element(view.getByRole('link', { name: 'Account', exact: true }))
      .not.toHaveAccessibleDescription(/Experimental/);
    await expect
      .element(view.getByRole('link', { name: 'General', exact: true }))
      .not.toBeInTheDocument();
    scope.permissions = { ...scope.permissions, canManageServer: true };
    await expect.element(view.getByRole('link', { name: 'General', exact: true })).toBeVisible();
    scope.permissions = { ...scope.permissions, canManageServer: false };
    await expect
      .element(view.getByRole('link', { name: 'General', exact: true }))
      .not.toBeInTheDocument();
  });

  it('shows beta maturity only when the custom emoji card is available', async () => {
    const view = await render(Overview);
    await expect.element(view.getByText('Beta', { exact: true })).not.toBeInTheDocument();
    scope.permissions = { ...scope.permissions, canManageEmojis: true };
    await expect
      .element(view.getByRole('link', { name: 'Custom emoji', exact: true }))
      .toHaveAccessibleDescription(/Beta/);
  });

  it('updates badges from this server and falls back when a new server has no maturity', async () => {
    const reported = new SvelteMap<string, string>();
    createTestServerScope({
      serverId: 'one.example.com',
      permissions: { canManageEmojis: true, canManageNeighbors: true },
      serverInfo: { featureMaturity: (id: string) => reported.get(id) }
    });
    const first = await render(Overview);
    const emoji = first.getByRole('link', { name: 'Custom emoji', exact: true });
    await expect.element(emoji).toHaveAccessibleDescription(/Beta/);
    const neighbors = first.getByRole('link', { name: 'Neighbors', exact: true });
    await expect.element(neighbors).not.toHaveAccessibleDescription(/Beta/);
    reported.set('customEmoji', 'stable');
    reported.set('neighbors', 'beta');
    await expect.element(emoji).not.toHaveAccessibleDescription(/Beta/);
    await expect.element(neighbors).toHaveAccessibleDescription(/Beta/);
    reported.clear();
    await expect.element(emoji).toHaveAccessibleDescription(/Beta/);
    reported.set('customEmoji', 'deprecated');
    await expect.element(emoji).toHaveAccessibleDescription(/Deprecated/);
    await first.unmount();
    createTestServerScope({ serverId: 'two.example.com', permissions: { canManageEmojis: true } });
    const second = await render(Overview);
    await expect
      .element(second.getByRole('link', { name: 'Custom emoji', exact: true }))
      .toHaveAccessibleDescription(/Beta/);
  });

  it('omits the Jobs card on a server version without a job queue', async () => {
    scope.permissions = { ...scope.permissions, canManageServer: true };
    const supported = await render(Overview);
    await expect
      .element(supported.getByRole('link', { name: 'Jobs', exact: true }))
      .toHaveAccessibleDescription(/Deprecated/);
    await supported.unmount();

    createTestServerScope({
      serverId: 'remote.example.com',
      permissions: { canManageServer: true },
      serverInfo: { limitedFeatures: ['backgroundJobs'] }
    });
    const limited = await render(Overview);
    await expect.element(limited.getByRole('link', { name: 'General', exact: true })).toBeVisible();
    await expect
      .element(limited.getByRole('link', { name: 'Jobs', exact: true }))
      .not.toBeInTheDocument();
  });

  it('shows the notice in Server only for available inactive privileged mode, including state changes', async () => {
    const view = await render(Overview);
    const notice = view.getByText(/To use your additional permissions/);
    await expect.element(notice).not.toBeInTheDocument();
    mode.set('available', false);
    await expect.element(notice).not.toBeInTheDocument();
    mode.set('available', true);
    await expect.element(notice).toBeVisible();
    await expect
      .element(view.getByRole('region', { name: 'Server', exact: true }))
      .toMatchTextContent('To use your additional permissions');
    mode.set('active', true);
    await expect.element(notice).not.toBeInTheDocument();
    mode.set('active', false);
    await expect.element(notice).toBeVisible();
    mode.set('available', false);
    await expect.element(notice).not.toBeInTheDocument();
  });

  it('keeps personal settings available while server permissions load', async () => {
    scope.permissions = { ...scope.permissions, loaded: false };
    const view = await render(Overview);
    await expect.element(view.getByRole('link', { name: 'Appearance' })).toBeVisible();
    await expect
      .element(view.getByRole('heading', { name: 'Server', exact: true }))
      .not.toBeInTheDocument();
    scope.permissions = { ...scope.permissions, loaded: true };
    await expect.element(view.getByRole('link', { name: 'Bots', exact: true })).toBeVisible();
  });
});

it('keeps desktop Updates in server settings', async () => {
  desktopUpdates.status = {
    revision: 0,
    version: '0.5.0',
    status: 'unavailable',
    busy: false,
    progress: null,
    availableVersion: null,
    automatic: false,
    channel: 'stable'
  };
  const view = await render(Overview);
  await expect
    .element(view.getByRole('link', { name: 'Updates' }))
    .toHaveAttribute('href', '/chat/remote.example.com/settings/desktop');
});
