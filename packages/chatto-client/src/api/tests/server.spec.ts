import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  getPublicServerInfo,
  listServerFeatures,
  InvalidPublicServerError,
  listNeighborhoodServers
} from '../server.js';
import {
  FeatureMaturity,
  GetServerResponse,
  ListFeaturesResponse,
  ListNeighborhoodServersResponse
} from '@chatto/api-types/chatto/discovery/v1/server_pb';

/**
 * Public discovery uses its own HTTP transport without Chatto's interceptors.
 * Stub `fetch` so the tests see the real request and answer with Connect JSON.
 */
const browserFetch = vi.fn<typeof fetch>();

function respondWith(
  message: GetServerResponse | ListNeighborhoodServersResponse | ListFeaturesResponse
) {
  browserFetch.mockResolvedValueOnce(
    new Response(message.toJsonString(), { headers: { 'Content-Type': 'application/json' } })
  );
}

/** The URL, options, and headers of one `fetch` call. */
function sentRequest(call = 0) {
  const [url, init] = browserFetch.mock.calls[call] ?? [];
  return { url: String(url), init, headers: new Headers(init?.headers) };
}

describe('public server discovery', () => {
  beforeEach(() => {
    browserFetch.mockReset();
    vi.stubGlobal('fetch', browserFetch);
  });

  afterEach(() => vi.unstubAllGlobals());

  it('loads the cached Neighborhood without authentication', async () => {
    respondWith(
      new ListNeighborhoodServersResponse({
        servers: [
          {
            origin: 'https://one.example',
            profile: {
              name: 'One',
              version: '0.5.0',
              description: 'First',
              logoUrl: '/assets/neighborhood/logo',
              welcomeMessage: 'ignored'
            },
            directNeighbor: true,
            recommendedByOrigins: ['https://two.example']
          },
          { origin: 'https://nameless.example', profile: { name: '' }, recommendedByOrigins: [] },
          { origin: '', profile: { name: 'No origin' }, recommendedByOrigins: [] }
        ]
      })
    );

    await expect(listNeighborhoodServers('https://chat.example.test')).resolves.toEqual([
      {
        origin: 'https://one.example',
        profile: {
          name: 'One',
          version: '0.5.0',
          description: 'First',
          iconUrl: '/assets/neighborhood/logo',
          bannerUrl: null
        },
        directNeighbor: true,
        recommendedByOrigins: ['https://two.example']
      }
    ]);
    const { url, headers } = sentRequest();
    expect(url).toBe(
      'https://chat.example.test/api/connect/chatto.discovery.v1.ServerDiscoveryService/ListNeighborhoodServers?connect=v1&encoding=json&message=%7B%7D'
    );
    expect(headers.get('Connect-Timeout-Ms')).toBe('10000');
    expect(headers.has('Authorization')).toBe(false);
  });

  it('loads public server metadata and maps the shared profile', async () => {
    respondWith(
      new GetServerResponse({
        profile: {
          name: 'Remote Chatto',
          version: '9.8.7',
          logoUrl: 'https://cdn/logo.webp',
          bannerUrl: 'https://cdn/banner.webp',
          welcomeMessage: 'welcome :MyCat:',
          description: 'description'
        },
        customEmojis: [
          {
            name: 'MyCat',
            imageUrl: 'http://internal/assets/emoji/a/v1',
            stillUrl: '/assets/emoji/a/still'
          },
          { name: 'HEART', imageUrl: '/assets/emoji/b/v1' },
          { name: 'Other', imageUrl: 'https://example.org/other' }
        ],
        login: {
          directRegistrationEnabled: true,
          directLoginEnabled: false,
          authorizeUrl: '/oauth/authorize',
          providers: [
            {
              id: 'hub',
              type: 'oidc',
              label: 'Chatto Hub',
              loginUrl: '/auth/providers/hub',
              issuerUrl: 'https://id.example',
              autoProvision: true
            }
          ]
        }
      })
    );

    const info = await getPublicServerInfo('https://chat.example.test');

    const { url, headers } = sentRequest();
    expect(url).toBe(
      'https://chat.example.test/api/connect/chatto.discovery.v1.ServerDiscoveryService/GetServer?connect=v1&encoding=json&message=%7B%7D'
    );
    expect(sentRequest().init?.method).toBe('GET');
    expect(sentRequest().init?.body).toBeNull();
    expect(headers.has('Content-Type')).toBe(false);
    expect(headers.has('Authorization')).toBe(false);
    expect(headers.get('Connect-Timeout-Ms')).toBe('10000');
    expect(info).toEqual({
      setupRequired: false,
      name: 'Remote Chatto',
      version: '9.8.7',
      authorizeUrl: '/oauth/authorize',
      directRegistrationEnabled: true,
      directLoginEnabled: false,
      accountCreationPolicy: 'open',
      welcomeMessage: 'welcome :MyCat:',
      customEmojis: [
        {
          name: 'MyCat',
          imageUrl: 'https://chat.example.test/assets/emoji/a/v1',
          stillUrl: 'https://chat.example.test/assets/emoji/a/still'
        }
      ],
      description: 'description',
      iconUrl: 'https://cdn/logo.webp',
      bannerUrl: 'https://cdn/banner.webp',
      authProviders: [
        {
          id: 'hub',
          type: 'oidc',
          label: 'Chatto Hub',
          loginUrl: '/auth/providers/hub',
          issuerUrl: 'https://id.example',
          autoProvision: true
        }
      ]
    });
  });

  it('omits browser credentials, referrers, and redirects from public discovery', async () => {
    respondWith(new GetServerResponse({ profile: { name: 'Chatto', version: '0.5.0' } }));

    expect((await getPublicServerInfo('https://chat.example.test')).customEmojis).toEqual([]);

    expect(sentRequest().init).toMatchObject({
      credentials: 'omit',
      redirect: 'error',
      referrerPolicy: 'no-referrer'
    });
  });

  it('preserves catalog entries unknown to this client through Connect JSON', async () => {
    const feature = {
      id: 'futureFeature',
      name: 'Future feature',
      description: 'A feature added after this client shipped.',
      introducedVersion: '9.0.0'
    };
    respondWith(new ListFeaturesResponse({ features: [feature] }));
    expect(await listServerFeatures('https://chat.example.test')).toMatchObject([feature]);
    expect(sentRequest().url).toContain('ServerDiscoveryService/ListFeatures');
  });

  it('distinguishes products, client-only features and legacy entries', async () => {
    respondWith(
      new ListFeaturesResponse({
        features: [
          { id: 'quickSwitcher', productId: 'quickSwitcher', clientOnly: true },
          { id: 'markServerRead', productId: 'notifications', clientOnly: false },
          { id: 'legacy' }
        ]
      })
    );
    expect(await listServerFeatures('https://chat.example.test')).toMatchObject([
      { id: 'quickSwitcher', productId: 'quickSwitcher', clientOnly: true, introducedVersion: '' },
      { id: 'markServerRead', productId: 'notifications', clientOnly: false },
      { id: 'legacy', productId: undefined, clientOnly: undefined }
    ]);
  });

  it('normalizes known maturity values and keeps entries from older and newer servers', async () => {
    const values = [
      FeatureMaturity.STABLE,
      FeatureMaturity.BETA,
      FeatureMaturity.EXPERIMENTAL,
      FeatureMaturity.DEPRECATED,
      FeatureMaturity.UNSPECIFIED,
      99
    ];
    browserFetch.mockResolvedValueOnce(
      new Response(
        JSON.stringify({
          features: [
            ...values.map((maturity, index) => ({ id: String(index), maturity })),
            { id: 'legacy' },
            { id: 'future', maturity: 'FEATURE_MATURITY_FUTURE' }
          ]
        }),
        { headers: { 'Content-Type': 'application/json' } }
      )
    );
    const features = await listServerFeatures('https://chat.example.test');
    expect(features.map((feature) => feature.maturity)).toEqual([
      'stable',
      'beta',
      'experimental',
      'deprecated',
      undefined,
      undefined,
      undefined,
      undefined
    ]);
  });

  it('sends optional catalog filters without ambient credentials or locale headers', async () => {
    respondWith(new ListFeaturesResponse());
    await listServerFeatures('https://chat.example.test', {
      locale: 'de-AT',
      introducedAfterVersion: '0.5.0-beta.17'
    });
    expect(sentRequest().init?.method).toBe('GET');
    expect(JSON.parse(new URL(sentRequest().url).searchParams.get('message')!)).toEqual({
      locale: 'de-AT',
      introducedAfterVersion: '0.5.0-beta.17'
    });
    expect(sentRequest().headers.has('Accept-Language')).toBe(false);
    expect(sentRequest().init?.credentials).toBe('omit');
  });

  it('treats an older server as an empty catalog but preserves network failures', async () => {
    browserFetch.mockResolvedValueOnce(
      new Response(JSON.stringify({ code: 'unimplemented', message: 'No method' }), {
        status: 501,
        headers: { 'Content-Type': 'application/json' }
      })
    );
    await expect(listServerFeatures('https://old.example.test')).resolves.toEqual([]);
    browserFetch.mockRejectedValueOnce(new TypeError('Network error'));
    await expect(listServerFeatures('https://offline.example.test')).rejects.toThrow();
  });

  it('uses profile defaults when optional public profile fields are absent', async () => {
    respondWith(new GetServerResponse({ profile: { name: 'Chatto', version: '' }, login: {} }));

    await expect(getPublicServerInfo('https://chat.example.test')).resolves.toMatchObject({
      name: 'Chatto',
      directLoginEnabled: true,
      welcomeMessage: null,
      description: null,
      iconUrl: null,
      bannerUrl: null
    });
  });

  it('rejects a response without a public server profile', async () => {
    respondWith(new GetServerResponse());

    await expect(getPublicServerInfo('https://invalid.example')).rejects.toBeInstanceOf(
      InvalidPublicServerError
    );
  });
});
