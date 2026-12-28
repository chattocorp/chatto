import { describe, it, expect } from 'vitest';
import { metadata, clientIdentity, authorizationURL, callbackCode } from './oauth';
import { serverOrigin } from './config';

const origin = 'https://reports.example';
const flow = { ...clientIdentity(origin), state: 'expected' };
const discovery = {
  authorizeUrl: '/oauth/authorize',
  authProviders: [
    { id: 'sky', type: 'atproto', label: '', loginUrl: '', issuerUrl: null, autoProvision: true }
  ]
};

describe('public client', () => {
  it('pins its own metadata and only the popup callback', () => {
    expect(metadata(origin)).toMatchObject({
      client_id: origin + '/oauth/client-metadata.json',
      client_uri: origin,
      application_type: 'web',
      grant_types: ['authorization_code', 'refresh_token'],
      response_types: ['code'],
      token_endpoint_auth_method: 'none',
      redirect_uris: [origin + '/servers/callback?mode=popup']
    });
    expect(flow.clientId).toBe(metadata(origin).client_id);
    expect(() => metadata('http://reports.example')).toThrow();
    expect(() => metadata(origin + '/other')).toThrow();
  });
  it.each(['localhost', 'reports.localhost', '127.0.0.1', '[::1]'])(
    'uses built-in loopback on %s',
    (host) => {
      const local = 'http://' + host + ':1234';
      expect(clientIdentity(local)).toEqual({
        clientId: 'chatto://loopback',
        redirectUri: local + '/servers/callback?mode=popup'
      });
    }
  );
  it('builds a pinned request and omits the hint on Continue', () => {
    const url = new URL(authorizationURL(discovery, flow, 'challenge', 'demo.example'));
    expect(url.origin).toBe(serverOrigin);
    expect(Object.fromEntries(url.searchParams)).toEqual({
      response_type: 'code',
      client_id: flow.clientId,
      redirect_uri: flow.redirectUri,
      state: flow.state,
      code_challenge: 'challenge',
      code_challenge_method: 'S256',
      provider_id: 'sky',
      login_hint: 'demo.example'
    });
    expect(authorizationURL(discovery, flow, 'challenge')).not.toContain('login_hint');
    expect(() =>
      authorizationURL({ ...discovery, authorizeUrl: '//elsewhere.example' }, flow, 'challenge')
    ).toThrow();
    expect(() =>
      authorizationURL({ ...discovery, authProviders: [] }, flow, 'challenge')
    ).toThrow();
  });
});
describe('popup response', () => {
  const base = flow.redirectUri + '&state=expected&iss=' + serverOrigin;
  const valid = base + '&code=example';
  it('distinguishes consent denial from a successful code', () => {
    expect(callbackCode(flow, valid)).toEqual({ code: 'example' });
    expect(callbackCode(flow, base + '&error=access_denied')).toBe('denied');
  });
  it.each([
    valid + '&state=expected',
    valid + '&iss=' + serverOrigin,
    valid + '&code=example',
    valid + '&error=access_denied',
    valid.replace('expected', 'other'),
    valid.replace(serverOrigin, 'https://other.example'),
    valid.replace('popup', 'other'),
    valid.replace('callback', 'other'),
    valid.replace(origin, 'https://other.example'),
    valid.replace('iss=', 'missing='),
    base,
    valid + '#extra'
  ])('rejects invalid callback %#', (value) => expect(callbackCode(flow, value)).toBeNull());
});
