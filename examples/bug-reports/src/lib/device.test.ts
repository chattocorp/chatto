import { beforeEach, afterEach, vi, describe, expect, it } from 'vitest';
import { emptyServerSession } from '@chatto/client/server/sessions';
import type { Login } from './signIn';
import { deviceSession, restoreState } from './device';
import { serverOrigin } from './config';

describe('session restoration', () => {
  const client = 'chatto://loopback';
  const record = {
    ...emptyServerSession(),
    id: 'server',
    url: serverOrigin,
    name: 'Chatto',
    iconUrl: null,
    addedAt: 1,
    oauthClientId: client,
    token: 'example',
    refreshToken: 'renewable',
    accessTokenExpiresAt: 1
  };
  it('lets the SDK renew a saved session after access expiry', () => {
    expect(restoreState([record], client)).toBe(record);
    expect(restoreState([], client)).toBe('signedOut');
  });
  it('requires a new sign-in after rejection or loss of the renewal credentials', () => {
    for (const invalid of [{ reauthRequiredAt: 1 }, { refreshToken: null }, { token: null }])
      expect(restoreState([{ ...record, ...invalid }], client)).toBe('expired');
  });
  it('does not contact an unconfigured server or use a different client identity', () => {
    expect(restoreState([{ ...record, url: 'https://other.example' }], client)).toBe('expired');
    expect(restoreState([record], 'other')).toBe('expired');
    expect(restoreState([record, record], client)).toBe('expired');
  });
});

class TestStorage {
  [key: string]: unknown;
  getItem(key: string) {
    return this[key] ?? null;
  }
  setItem(key: string, value: string) {
    this[key] = value;
  }
  removeItem(key: string) {
    delete this[key];
  }
  key(index: number) {
    return Object.keys(this)[index] ?? null;
  }
  get length() {
    return Object.keys(this).length;
  }
}

function login(): Login {
  return {
    info: {
      name: 'Chatto',
      version: '0.6.1',
      authorizeUrl: '/oauth/authorize',
      authProviders: [],
      directRegistrationEnabled: false,
      directLoginEnabled: false,
      accountCreationPolicy: 'open',
      welcomeMessage: null,
      description: null,
      iconUrl: null,
      bannerUrl: null
    },
    user: { id: 'viewer', login: 'example', displayName: null, avatarUrl: null },
    credentials: {
      token: crypto.randomUUID(),
      refreshToken: crypto.randomUUID(),
      expiresIn: 900,
      refreshTokenExpiresIn: 86400,
      oauthClientId: 'chatto://loopback'
    }
  };
}

describe('device session cleanup', () => {
  let storage: TestStorage;
  let revocations: number;
  beforeEach(() => {
    storage = new TestStorage();
    revocations = 0;
    vi.stubGlobal('localStorage', storage);
    vi.stubGlobal('sessionStorage', new TestStorage());
    vi.stubGlobal('location', { origin: 'http://localhost:1234' });
    vi.stubGlobal('fetch', (url: string) => {
      if (String(url) === serverOrigin + '/auth/logout') {
        revocations++;
        return Promise.resolve(new Response(null, { status: 503 }));
      }
      return new Promise(() => {});
    });
  });
  afterEach(() => vi.unstubAllGlobals());
  function open(input?: Login) {
    const session = deviceSession(input);
    if (typeof session === 'string') throw new Error('Expected a session');
    return session;
  }
  it('treats a shared session removed in another tab as expiry so the page keeps drafts', () => {
    const session = open(login());
    const leave = vi.fn();
    try {
      session.onStorage({ key: 'chatto:instances' }, leave);
      storage.removeItem('chatto:instances');
      session.onStorage({ key: 'report:example' }, leave);
      expect(leave).not.toHaveBeenCalled();
      session.onStorage({ key: 'chatto:instances' }, leave);
      expect(leave).toHaveBeenCalledExactlyOnceWith('expiredElsewhere');
    } finally {
      session.close();
    }
  });

  it('distinguishes a blocked storage probe from a session setup error', () => {
    vi.spyOn(storage, 'setItem').mockImplementationOnce(() => {
      throw new Error('Storage disabled');
    });
    expect(deviceSession()).toBe('storageBlocked');
    vi.stubGlobal('location', { origin: 'invalid' });
    expect(() => deviceSession()).toThrow();
  });

  it('leaves a newer sign-in intact when an old tab expires', async () => {
    open(login()).close();
    const older = storage;
    const newer = new TestStorage();
    vi.stubGlobal('localStorage', newer);
    open(login()).close();
    const keys = Object.keys(newer);
    vi.stubGlobal('localStorage', older);
    const stale = open();
    vi.stubGlobal('localStorage', newer);
    await stale.signOut(false);
    expect(Object.keys(newer)).toEqual(keys);
    open().close();
    expect(revocations).toBe(0);
  });
  it('starts revocation before replacement and clears orphan credentials even if logout fails', async () => {
    open(login()).close();
    const session = open(login());
    expect(revocations).toBe(1);
    storage.setItem('chatto:i:orphan:authentication', 'orphan');
    storage.setItem('report:example', 'root');
    storage.setItem('unrelated', 'value');
    expect(await session.signOut(true)).toBe(false);
    expect(revocations).toBe(2);
    expect(Object.keys(storage)).toEqual(['unrelated']);
  });
});
