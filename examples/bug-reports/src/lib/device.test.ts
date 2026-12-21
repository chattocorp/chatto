import { describe, expect, it } from 'vitest';
import { emptyServerSession } from '@chatto/client/server/sessions';
import { restoreState } from './device';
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
