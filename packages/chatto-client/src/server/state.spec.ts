import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as serverApi from '../api/server.js';
import type { PublicServerInfo } from '../api/server.js';
import { ServerRuntimeConfig } from '@chatto/api-types/api/v1/server_state_pb';
import type { ProjectedServerState } from './projection.js';
import { ServerInfoState, serverDisplayName } from './state.js';

function publicServerInfo(overrides: Partial<PublicServerInfo> = {}): PublicServerInfo {
  return {
    name: 'Acme',
    version: '0.7.0',
    authorizeUrl: '/oauth/authorize',
    directRegistrationEnabled: false,
    directLoginEnabled: false,
    accountCreationPolicy: 'open',
    welcomeMessage: 'welcome',
    description: 'a server for acme',
    iconUrl: 'https://icon',
    bannerUrl: 'https://banner',
    authProviders: [],
    ...overrides
  };
}

describe('ServerInfoState.init()', () => {
  let consoleError: ReturnType<typeof vi.spyOn>;

  beforeEach(() => {
    consoleError = vi.spyOn(console, 'error').mockImplementation(() => {});
    vi.spyOn(serverApi, 'listServerFeatures').mockResolvedValue([]);
  });

  afterEach(() => {
    consoleError.mockRestore();
    vi.restoreAllMocks();
  });

  it.each(['0.5.0', '0.6.0'])('hides global logout without a capability on %s', async (version) => {
    const state = new ServerInfoState(
      'https://acme.test',
      async () => publicServerInfo({ version }),
      () => null,
      false,
      true
    );
    await state.init();
    expect(state.supportsAllSessionsSignOut).toBe(false);
  });

  it.each([
    ['0.6.1', true, false],
    ['0.7.0-alpha.12', true, false],
    ['0.7.0-beta.0', false, true],
    ['0.7.0', false, true],
    ['unknown', true, false],
    ['0.6.2-dev', false, false],
    ['0.6.2-dev', true, true]
  ])('gates private rooms for %s with advertisement %s', async (version, advertised, supported) => {
    if (advertised) {
      vi.mocked(serverApi.listServerFeatures).mockResolvedValue([
        {
          id: 'privateRooms',
          name: 'Private rooms',
          description: 'Create a private room.',
          introducedVersion: '0.7.0-beta.0'
        }
      ]);
    }
    const state = new ServerInfoState(
      'https://acme.test',
      async () => publicServerInfo({ version }),
      undefined,
      false,
      true
    );
    await state.init();
    expect(state.supportsPrivateRooms).toBe(supported);
  });

  it.each([
    ['0.6.1', false],
    ['0.7.0-beta.0', true],
    ['0.6.2-dev', undefined],
    ['unknown', undefined]
  ])('selects the group layout read for %s', async (version, expected) => {
    const state = new ServerInfoState(
      'https://acme.test',
      async () => publicServerInfo({ version }),
      undefined,
      false,
      true
    );
    await state.init();
    expect(state.supportsRoomGroupLayout).toBe(expected);
    vi.mocked(serverApi.listServerFeatures).mockResolvedValueOnce([
      {
        id: 'roomGroupLayout',
        name: 'Group layout',
        description: 'Read one group.',
        introducedVersion: '0.7.0-beta.0'
      }
    ]);
    await state.refreshProfile();
    await vi.waitFor(() => expect(state.supportsRoomGroupLayout).toBe(true));
  });

  it.each(['0.6.1', '0.7.0', '0.6.2-dev', 'unknown'])(
    'only recommends an API key upgrade for known old servers (%s)',
    async (version) => {
      const state = new ServerInfoState(
        'https://acme.test',
        async () => publicServerInfo({ version }),
        undefined,
        false,
        true
      );
      await state.init();
      expect(state.supportsApiKeys).toBe(false);
      expect(state.apiKeyUpgradeVersion).toBe(version === '0.6.1' ? '0.7.0-beta.0' : undefined);
      vi.mocked(serverApi.listServerFeatures).mockResolvedValueOnce([
        {
          id: 'apiKeys',
          name: 'API keys',
          description: 'Manage keys.',
          introducedVersion: '0.7.0-beta.0'
        }
      ]);
      await state.refreshProfile();
      await vi.waitFor(() => expect(state.supportsApiKeys).toBe(true));
      expect(state.apiKeyUpgradeVersion).toBeUndefined();
    }
  );

  it('enables a server read only while the current catalog advertises it', async () => {
    const state = new ServerInfoState(
      'https://remote.test',
      async () => publicServerInfo(),
      () => null,
      false,
      true
    );
    await state.init();
    expect(state.supportsMarkServerRead).toBe(false);
    vi.mocked(serverApi.listServerFeatures).mockResolvedValueOnce([
      {
        id: 'markServerRead',
        name: 'Mark server as read',
        description: 'All rooms',
        introducedVersion: '0.7.0-beta.0'
      }
    ]);
    await state.refreshProfile();
    await vi.waitFor(() => expect(state.supportsMarkServerRead).toBe(true));
    await state.refreshProfile();
    expect(state.supportsMarkServerRead).toBe(false);
  });

  it('uses the advertised capability, including for the origin server', async () => {
    vi.mocked(serverApi.listServerFeatures).mockResolvedValue([
      {
        id: 'allSessionsSignOut',
        name: 'Sign out',
        description: 'All sessions',
        introducedVersion: '0.7.0-beta.0'
      }
    ]);
    const state = new ServerInfoState(
      'https://acme.test',
      async () => publicServerInfo(),
      () => null,
      true,
      true
    );
    await state.init();
    await vi.waitFor(() => expect(state.supportsAllSessionsSignOut).toBe(true));
    vi.mocked(serverApi.listServerFeatures).mockRejectedValue(new Error('offline'));
    await state.refreshProfile();
    expect(state.supportsAllSessionsSignOut).toBe(false);
  });

  it('keeps maturity per server and drops it when discovery fails', async () => {
    const feature = {
      id: 'customEmoji',
      name: 'Emoji',
      description: 'Custom emoji',
      introducedVersion: '0.7.0-beta.0'
    };
    vi.mocked(serverApi.listServerFeatures)
      .mockResolvedValueOnce([{ ...feature, maturity: 'stable' }])
      .mockResolvedValueOnce([{ ...feature, maturity: 'beta' }]);
    const first = new ServerInfoState('https://one.test', undefined, undefined, false, true);
    const second = new ServerInfoState('https://two.test', undefined, undefined, false, true);
    first.applyDiscovery(publicServerInfo());
    second.applyDiscovery(publicServerInfo());
    await vi.waitFor(() => {
      expect(first.featureMaturity(feature.id)).toBe('stable');
      expect(second.featureMaturity(feature.id)).toBe('beta');
    });
    vi.mocked(serverApi.listServerFeatures).mockRejectedValueOnce(new Error('offline'));
    first.applyDiscovery(publicServerInfo());
    expect(first.featureMaturity(feature.id)).toBeUndefined();
    expect(second.featureMaturity(feature.id)).toBe('beta');
  });

  it('does not read the catalog unless the host opts in', async () => {
    const state = new ServerInfoState('https://bot.test', async () => publicServerInfo());
    await state.init();
    await state.refreshProfile();
    expect(serverApi.listServerFeatures).not.toHaveBeenCalled();
    expect(state.supportsAllSessionsSignOut).toBe(false);
  });

  it('reads capabilities when the registry supplies a profile after sign-in', async () => {
    vi.mocked(serverApi.listServerFeatures).mockResolvedValue([
      {
        id: 'allSessionsSignOut',
        name: 'Sign out',
        description: 'All sessions',
        introducedVersion: '0.7.0-beta.0'
      }
    ]);
    const state = new ServerInfoState('https://acme.test', undefined, undefined, false, true);
    state.applyDiscovery(publicServerInfo());
    expect(state.supportsAllSessionsSignOut).toBe(false);
    await vi.waitFor(() => expect(state.supportsAllSessionsSignOut).toBe(true));
    expect(serverApi.listServerFeatures).toHaveBeenCalledTimes(1);
  });

  it.each(['resolve', 'reject'] as const)(
    'ignores a stale catalog %s after a newer discovery',
    async (outcome) => {
      type Features = Awaited<ReturnType<typeof serverApi.listServerFeatures>>;
      let resolve!: (features: Features) => void;
      let reject!: (error: Error) => void;
      const pending = new Promise<Features>((yes, no) => {
        resolve = yes;
        reject = no;
      });
      vi.mocked(serverApi.listServerFeatures).mockReturnValueOnce(pending);
      const state = new ServerInfoState(
        'https://acme.test',
        async () => publicServerInfo(),
        undefined,
        false,
        true
      );
      await state.init();
      expect(state.supportsAllSessionsSignOut).toBe(false);
      await state.refreshProfile();
      expect(state.supportsAllSessionsSignOut).toBe(false);
      if (outcome === 'resolve') {
        resolve([
          {
            id: 'allSessionsSignOut',
            maturity: 'beta',
            name: 'Sign out',
            description: 'All sessions',
            introducedVersion: '0.7.0-beta.0'
          }
        ]);
      } else {
        reject(new Error('stale failure'));
      }
      await pending.catch(() => {});
      // Flush the catalog catch/then chain before checking its rejected generation.
      await Promise.resolve();
      expect(state.supportsAllSessionsSignOut).toBe(false);
      expect(state.featureMaturity('allSessionsSignOut')).toBeUndefined();
      expect(serverApi.listServerFeatures).toHaveBeenCalledTimes(2);
    }
  );

  it('populates fields and clears loading on success', async () => {
    const loader = vi.fn<() => Promise<PublicServerInfo>>().mockResolvedValue(publicServerInfo());
    const state = new ServerInfoState('https://acme.test', loader);

    await state.init();

    expect(loader).toHaveBeenCalledWith('https://acme.test');
    expect(state.loading).toBe(false);
    expect(state.error).toBeNull();
    expect(state.name).toBe('Acme');
    expect(state.version).toBe('0.7.0');
    expect(state.isSupportedVersion).toBe(true);
    expect(state.lastDiscoveredAt).not.toBeNull();
    expect(state.compatibility.status).toBe('supported');
    expect(state.welcomeMessage).toBe('welcome');
    expect(state.description).toBe('a server for acme');
    expect(state.directRegistrationEnabled).toBe(false);
    expect(state.directLoginEnabled).toBe(false);
    expect(state.videoProcessingEnabled).toBe(false);
    expect(state.messageEditWindowSeconds).toBe(3 * 60 * 60);
    expect(consoleError).not.toHaveBeenCalled();
  });

  it('refreshes the configured providers with discovery', async () => {
    const info = publicServerInfo({
      authProviders: [
        {
          id: 'company',
          type: 'oidc',
          label: 'Company SSO',
          loginUrl: '/auth/company',
          issuerUrl: null,
          autoProvision: true
        }
      ]
    });
    const state = new ServerInfoState('https://acme.test', async () => info);
    await state.init();
    expect(state.authProviders).toEqual(info.authProviders);

    info.authProviders = [];
    await state.refreshProfile();
    expect(state.authProviders).toEqual([]);
  });

  it('keeps the admission hint unknown until discovery and refreshes it', async () => {
    const loader = vi
      .fn<() => Promise<PublicServerInfo>>()
      .mockResolvedValue(publicServerInfo({ accountCreationPolicy: 'open' }));
    const state = new ServerInfoState('https://acme.test', loader);
    expect(state.accountCreationPolicy).toBeNull();
    await state.init();
    expect(state.accountCreationPolicy).toBe('open');
    loader.mockResolvedValue(publicServerInfo({ accountCreationPolicy: 'invite_only' }));
    await state.refreshProfile();
    expect(state.accountCreationPolicy).toBe('invite_only');
  });

  it('coalesces concurrent discovery requests', async () => {
    let resolve!: (info: PublicServerInfo) => void;
    const loader = vi.fn<() => Promise<PublicServerInfo>>().mockImplementation(
      () =>
        new Promise((done) => {
          resolve = done;
        })
    );
    const state = new ServerInfoState('https://acme.test', loader);

    const first = state.init();
    const second = state.init();
    expect(loader).toHaveBeenCalledTimes(1);

    const info = publicServerInfo({ setupRequired: true });
    resolve(info);
    await Promise.all([first, second]);
    expect(state.discovery).toEqual(info);

    expect(state.name).toBe('Acme');
    expect(state.loading).toBe(false);
  });

  it('shares failure and permits a fresh discovery retry', async () => {
    const info = publicServerInfo();
    const loader = vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValue(info);
    const state = new ServerInfoState('https://acme.test', loader);

    await Promise.all([state.init(), state.init()]);
    expect(state.discovery).toBeNull();
    expect(loader).toHaveBeenCalledOnce();
    expect(state.loading).toBe(false);
    expect(state.error).toBeInstanceOf(Error);
    await state.init();
    expect(state.discovery).toEqual(info);
    expect(loader).toHaveBeenCalledTimes(2);
    expect(state.error).toBeNull();
  });

  it('loads and replaces configured providers from public discovery', async () => {
    const provider = {
      id: 'chatto-id',
      type: 'oidc',
      label: 'Chatto ID',
      loginUrl: '/auth/providers/chatto-id',
      issuerUrl: 'https://chatto.id',
      autoProvision: true
    };
    const loader = vi
      .fn<() => Promise<PublicServerInfo>>()
      .mockResolvedValue(publicServerInfo({ authProviders: [provider] }));
    const state = new ServerInfoState('https://acme.test', loader);
    expect(state.authProviders).toEqual([]);
    await state.init();
    expect(state.authProviders).toEqual([provider]);
    loader.mockResolvedValue(publicServerInfo());
    await state.refreshProfile();
    expect(state.authProviders).toEqual([]);
  });

  it('refreshes profile fields without toggling initial loading state', async () => {
    const loader = vi.fn<() => Promise<PublicServerInfo>>().mockResolvedValue(
      publicServerInfo({
        name: 'Fresh',
        directRegistrationEnabled: true,
        welcomeMessage: 'fresh welcome',
        description: 'fresh description',
        iconUrl: 'https://fresh-icon',
        bannerUrl: 'https://fresh-banner'
      })
    );
    const state = new ServerInfoState('https://fresh.test', loader);
    state.loading = false;

    await state.refreshProfile();

    expect(state.loading).toBe(false);
    expect(state.name).toBe('Fresh');
    expect(state.welcomeMessage).toBe('fresh welcome');
    expect(state.description).toBe('fresh description');
    expect(state.iconUrl).toBe('https://fresh-icon');
    expect(state.bannerUrl).toBe('https://fresh-banner');
  });

  it('logs and sets error when Connect server metadata fails', async () => {
    const loader = vi
      .fn<() => Promise<PublicServerInfo>>()
      .mockRejectedValue(new Error('[Network] Failed to fetch'));
    const state = new ServerInfoState('https://chatto.run', loader);

    await state.init();

    expect(state.loading).toBe(false);
    expect(state.error).toMatchObject({ message: '[Network] Failed to fetch' });
    expect(state.name).toBe('Chatto'); // default unchanged
    expect(state.compatibility.status).toBe('unreachable');
    expect(consoleError).toHaveBeenCalledTimes(1);
    expect(consoleError.mock.calls[0][0]).toContain('https://chatto.run');
    expect(consoleError.mock.calls[0][0]).toContain('failed to load server info');
  });

  it('logs and sets error when the Connect loader rejects', async () => {
    const loader = vi.fn<() => Promise<PublicServerInfo>>().mockRejectedValue(new Error('boom'));
    const state = new ServerInfoState('https://chatto.run', loader);

    await state.init();

    expect(state.loading).toBe(false);
    expect(state.error).toMatchObject({ message: 'boom' });
    expect(consoleError).toHaveBeenCalledTimes(1);
    expect(consoleError.mock.calls[0][0]).toContain('https://chatto.run');
    expect(consoleError.mock.calls[0][0]).toContain('failed to load server info');
  });

  it('does not throw — failure must be isolated to this server', async () => {
    const loader = vi.fn<() => Promise<PublicServerInfo>>().mockRejectedValue(new Error('boom'));
    const state = new ServerInfoState('unknown', loader);

    // Must resolve, not reject.
    await expect(state.init()).resolves.toBeUndefined();
  });

  it('loads public profile fields through ConnectRPC', async () => {
    const loader = vi.fn<() => Promise<PublicServerInfo>>().mockResolvedValue(
      publicServerInfo({
        name: 'Connect Server',
        directRegistrationEnabled: false,
        welcomeMessage: 'hello from connect',
        description: 'protobuf path',
        iconUrl: 'https://cdn/icon.webp',
        bannerUrl: 'https://cdn/banner.webp'
      })
    );
    const state = new ServerInfoState('https://connect.test', loader);

    await state.init();

    expect(loader).toHaveBeenCalledWith('https://connect.test');
    expect(state.error).toBeNull();
    expect(state.name).toBe('Connect Server');
    expect(state.directRegistrationEnabled).toBe(false);
    expect(state.welcomeMessage).toBe('hello from connect');
    expect(state.description).toBe('protobuf path');
    expect(state.iconUrl).toBe('https://cdn/icon.webp');
    expect(state.bannerUrl).toBe('https://cdn/banner.webp');
  });

  it('rejects a legacy pre-0.5 server without the projection stream', async () => {
    const loader = vi
      .fn<() => Promise<PublicServerInfo>>()
      .mockResolvedValue(publicServerInfo({ version: '0.4.12' }));
    const state = new ServerInfoState('https://legacy.test', loader);

    await state.init();

    expect(state.compatibility).toMatchObject({
      status: 'unsupported',
      reason: 'server-too-old'
    });
    expect(state.isSupportedVersion).toBe(false);
  });

  it('reads runtime settings from the projection and falls back to defaults', () => {
    let projected: ProjectedServerState | null = null;
    const state = new ServerInfoState('https://acme.test', vi.fn(), () => projected);

    expect(state.motd).toBeNull();
    expect(state.livekitUrl).toBeNull();
    expect(state.maxUploadSize).toBe(25 * 1024 * 1024);
    expect(state.messageEditWindowSeconds).toBe(3 * 60 * 60);

    projected = {
      motd: 'Hello',
      runtime: new ServerRuntimeConfig({
        livekitUrl: 'wss://livekit.acme.test',
        videoProcessingEnabled: true,
        maxUploadSize: 1024n,
        maxVideoUploadSize: 2048n,
        messageEditWindowSeconds: 60
      })
    };

    expect(state.motd).toBe('Hello');
    expect(state.livekitUrl).toBe('wss://livekit.acme.test');
    expect(state.videoProcessingEnabled).toBe(true);
    expect(state.maxUploadSize).toBe(1024);
    expect(state.maxVideoUploadSize).toBe(1024);
    expect(state.messageEditWindowSeconds).toBe(60);

    // A projection reset clears the settings again.
    projected = null;

    expect(state.livekitUrl).toBeNull();
    expect(state.maxUploadSize).toBe(25 * 1024 * 1024);
  });
});

describe('ServerInfoState.compatibilityProblem', () => {
  it('refreshes feature limitations after an upgrade', async () => {
    let version = '0.5.0-beta.11';
    const state = new ServerInfoState(
      'https://acme.test',
      async () => publicServerInfo({ version }),
      () => null,
      false,
      true
    );
    expect(state.limitedFeatures).toEqual([]);
    await state.init();
    expect(state.limitedFeatures).toEqual([
      'threadViews',
      'independentSlowMode',
      'backgroundJobs',
      'shieldRoleSelection',
      'customStatus'
    ]);
    version = '0.5.0-beta.16';
    await state.init();
    expect(state.limitedFeatures).toEqual([
      'independentSlowMode',
      'backgroundJobs',
      'shieldRoleSelection',
      'customStatus'
    ]);
    version = '0.5.0-beta.18';
    await state.init();
    expect(state.limitedFeatures).toEqual([
      'backgroundJobs',
      'shieldRoleSelection',
      'customStatus'
    ]);
    version = '0.6.0';
    await state.init();
    expect(state.limitedFeatures).toEqual(['customStatus']);
    version = '0.7.0-beta.0';
    await state.init();
    expect(state.limitedFeatures).toEqual([]);
  });

  it.each([
    ['0.5.0-beta.8', false, 'server-too-old'],
    ['0.5.0-beta.9', true, null],
    ['0.5.0-beta.15-custom', true, null],
    ['0.5.0-beta.16', true, null],
    ['dev', true, null]
  ] as const)('uses the connection floor for %s', async (version, connectable, problem) => {
    const state = new ServerInfoState(
      'https://acme.test',
      async () => publicServerInfo({ version }),
      () => null,
      false,
      true
    );
    expect(state.canConnect).toBe(false);
    await state.init();
    expect(state.canConnect).toBe(connectable);
    expect(state.blockingCompatibilityProblem).toBe(problem);
  });

  it.each(['0.4.0', 'dev', ''])('bypasses version checks for origin %s', async (version) => {
    const state = new ServerInfoState(
      'https://origin.test',
      async () => publicServerInfo({ version }),
      undefined,
      true
    );
    expect(state.canConnect).toBe(true);
    await state.init();
    expect(state.compatibility.status).toBe('supported');
    expect(state.compatibilityProblem).toBeNull();
    expect(state.blockingCompatibilityProblem).toBeNull();
    expect(state.limitedFeatures).toEqual([]);
  });
  beforeEach(() => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('has no problem while the first discovery is in flight', () => {
    const state = new ServerInfoState('https://acme.test', () => new Promise(() => {}));
    void state.init();

    expect(state.compatibility.status).toBe('unknown');
    expect(state.compatibilityProblem).toBeNull();
  });

  it('reports no problem for a supported server', async () => {
    const state = new ServerInfoState('https://acme.test', async () => publicServerInfo());
    await state.init();

    expect(state.compatibilityProblem).toBeNull();
  });

  it('reports a server that is too old', async () => {
    const state = new ServerInfoState('https://acme.test', async () =>
      publicServerInfo({ version: '0.5.0-beta.7' })
    );
    await state.init();

    expect(state.compatibilityProblem).toBe('server-too-old');
  });

  it('keeps the previous problem while a retry is in flight', async () => {
    let finish!: (info: PublicServerInfo) => void;
    const loader = vi
      .fn<() => Promise<PublicServerInfo>>()
      .mockRejectedValueOnce(new Error('offline'))
      .mockImplementationOnce(() => new Promise((resolve) => (finish = resolve)))
      .mockImplementationOnce(() => new Promise((resolve) => (finish = resolve)));
    const state = new ServerInfoState('https://acme.test', loader);
    await state.init();
    expect(state.compatibilityProblem).toBe('unreachable');

    const unreachableRetry = state.init();
    expect(state.loading).toBe(true);
    expect(state.compatibilityProblem).toBe('unreachable');
    finish(publicServerInfo({ version: '0.5.0-beta.7' }));
    await unreachableRetry;
    expect(state.compatibilityProblem).toBe('server-too-old');

    const upgradeRetry = state.init();
    expect(state.compatibilityProblem).toBe('server-too-old');
    finish(publicServerInfo());
    await upgradeRetry;
    expect(state.compatibilityProblem).toBeNull();
  });
});

describe('serverDisplayName()', () => {
  it('prefers a saved name only while discovery keeps the default name', async () => {
    const loader = vi.fn<() => Promise<PublicServerInfo>>().mockResolvedValue(publicServerInfo());
    const state = new ServerInfoState('https://acme.test', loader);

    expect(serverDisplayName(state, 'Saved')).toBe('Saved');
    expect(serverDisplayName(state, null)).toBe('Chatto');

    await state.init();

    expect(serverDisplayName(state, 'Saved')).toBe('Acme');
  });
});
