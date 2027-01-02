import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import {
  ListFeaturesRequest,
  ListFeaturesResponse
} from '@chatto/api-types/chatto/discovery/v1/server_pb';
import { ServerInfoState } from '@chatto/client/server/state';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { setReactiveLocale } from '$lib/i18n/state.svelte';
import { queryClient } from '$lib/query/client';
import { createTestServerScope } from '$lib/test-utils/serverScope.svelte';
import ServerInfoPage from './+page.svelte';

vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

describe('public feature catalog on Server information', () => {
  const requests: { locale?: string; introducedAfterVersion?: string }[] = [];
  let info: ServerInfoState;
  beforeEach(async () => {
    queryClient.clear();
    requests.length = 0;
    await loadLocaleMessages('en-GB');
    setReactiveLocale('en-GB');
    info = new ServerInfoState();
    info.name = 'Remote';
    info.version = '0.6.0';
    info.loading = false;
    info.lastDiscoveredAt = Date.now();
    createTestServerScope({ store: { serverInfo: info } });
    // Public discovery owns its HTTP transport. Exercise the real generated
    // client and JSON codec while retaining fetch for unrelated browser work.
    const originalFetch = globalThis.fetch;
    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
      const request = new Request(input, init);
      const url = new URL(request.url);
      if (!url.pathname.endsWith('ServerDiscoveryService/ListFeatures'))
        return originalFetch(input, init);
      expect(request.method).toBe('GET');
      expect(url.searchParams.get('encoding')).toBe('json');
      const filters = ListFeaturesRequest.fromJsonString(url.searchParams.get('message')!);
      requests.push(filters);
      return new Response(
        new ListFeaturesResponse({
          features: [
            {
              id: 'future-feature',
              productId: 'future-feature',
              name: filters.locale === 'de-DE' ? 'Neue Funktion' : 'Future feature',
              description: 'An unfamiliar feature.',
              introducedVersion: '9.0.0'
            }
          ]
        }).toJsonString(),
        { headers: { 'Content-Type': 'application/json' } }
      );
    });
  });
  afterEach(() => {
    vi.restoreAllMocks();
    queryClient.clear();
  });

  it('loads on entry, reuses the cache, and changes keys with locale and server version', async () => {
    expect(requests).toHaveLength(0);
    const first = await render(ServerInfoPage);
    await expect
      .element(first.getByRole('heading', { name: 'Future feature', level: 3 }))
      .toBeVisible();
    expect(requests).toHaveLength(1);
    expect(requests[0].locale).toBe('en-GB');
    expect(requests[0].introducedAfterVersion).toBeUndefined();
    await expect
      .element(first.getByRole('heading', { name: 'Future feature', level: 5 }))
      .toBeVisible();
    await first.unmount();
    const second = await render(ServerInfoPage);
    await expect
      .element(second.getByRole('heading', { name: 'Future feature', level: 3 }))
      .toBeVisible();
    expect(requests).toHaveLength(1);
    setReactiveLocale('de-DE');
    await expect
      .element(second.getByRole('heading', { name: 'Neue Funktion', level: 3 }))
      .toBeVisible();
    expect(requests).toHaveLength(2);
    info.version = '0.7.0';
    await vi.waitFor(() => expect(requests).toHaveLength(3));
  });

  it('shows the origin catalog without frontend upgrade advice', async () => {
    const origin = new ServerInfoState('origin', undefined, () => null, true);
    origin.loading = false;
    origin.lastDiscoveredAt = Date.now();
    createTestServerScope({ store: { serverInfo: origin } });
    const screen = await render(ServerInfoPage);
    await expect.element(screen.getByText('No known compatibility issues')).toBeVisible();
    await expect
      .element(screen.getByRole('heading', { name: 'Future feature', level: 3 }))
      .toBeVisible();
    await expect.element(screen.getByRole('link', { name: 'Sign in' })).not.toBeInTheDocument();
    expect(screen.container.querySelector('#frontend-future-feature')).toBeNull();
    expect(requests).toHaveLength(1);
  });
  it('keeps origin compatibility when the catalog is pending or unavailable and retries', async () => {
    const origin = new ServerInfoState('origin', undefined, () => null, true);
    origin.loading = false;
    origin.lastDiscoveredAt = Date.now();
    createTestServerScope({ viewer: null, store: { serverInfo: origin } });
    const pending = Promise.withResolvers<Response>();
    vi.mocked(globalThis.fetch).mockReturnValueOnce(pending.promise);
    const screen = await render(ServerInfoPage);
    await expect
      .element(screen.getByRole('link', { name: 'Sign in' }))
      .toHaveAttribute('href', '/login');
    const supported = screen.getByText('No known compatibility issues');
    await expect.element(supported).toBeVisible();
    await expect.element(screen.getByRole('heading', { name: 'Features' })).toBeVisible();
    pending.resolve(
      new Response(JSON.stringify({ code: 'failed_precondition', message: 'Unavailable' }), {
        status: 400,
        headers: { 'Content-Type': 'application/json' }
      })
    );
    const retry = screen.getByRole('button', { name: 'Try again' });
    await expect.element(retry).toBeVisible();
    expect(retry.element().closest('#compatibility')).toBeNull();
    await expect.element(supported).toBeVisible();
    await retry.click();
    await expect.element(screen.getByRole('heading', { name: 'Future feature' })).toBeVisible();
  });
});
