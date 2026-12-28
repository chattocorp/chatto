/** Browser client identity (ADR-071) and the two ends of one popup transaction. */
import { isOAuthCallback } from '@chatto/client/auth/oauth';
import type { PublicServerInfo } from '@chatto/client/api/server';
import { botName, serverOrigin } from './config';

function loopback(host: string) {
  return ['localhost', '127.0.0.1', '[::1]'].includes(host) || host.endsWith('.localhost');
}

/** A deployed client must publish this document on its own HTTPS origin. */
export function metadata(origin: string) {
  const url = new URL(origin);
  if (
    origin !== url.origin ||
    (url.protocol !== 'https:' && !(url.protocol === 'http:' && loopback(url.hostname)))
  ) {
    throw new Error('Set PUBLIC_APP_ORIGIN to an HTTPS origin without a trailing slash.');
  }
  return {
    client_id: origin + '/oauth/client-metadata.json',
    client_name: 'Talk to ' + botName,
    client_uri: origin,
    application_type: 'web',
    token_endpoint_auth_method: 'none',
    grant_types: ['authorization_code', 'refresh_token'],
    response_types: ['code'],
    redirect_uris: [origin + '/servers/callback?mode=popup']
  };
}

/** Loopback uses the server's built-in client. No remote server can fetch local metadata. */
export function clientIdentity(origin: string) {
  const document = metadata(origin);
  return {
    clientId: loopback(new URL(origin).hostname) ? 'chatto://loopback' : document.client_id,
    redirectUri: document.redirect_uris[0]
  };
}

/** Use the discovered endpoint only on the configured Chatto origin. */
export function authorizationURL(
  info: Pick<PublicServerInfo, 'authorizeUrl' | 'authProviders'>,
  flow: { clientId: string; redirectUri: string; state: string },
  challenge: string,
  handle?: string
) {
  const url = new URL(info.authorizeUrl, serverOrigin);
  const provider = info.authProviders.find((p) => p.type === 'atproto');
  if (
    !provider?.id ||
    !info.authorizeUrl ||
    url.origin !== serverOrigin ||
    url.username ||
    url.password ||
    url.hash
  )
    throw new Error('Invalid sign-in configuration');
  url.search = new URLSearchParams({
    response_type: 'code',
    client_id: flow.clientId,
    redirect_uri: flow.redirectUri,
    code_challenge_method: 'S256',
    code_challenge: challenge,
    state: flow.state,
    provider_id: provider.id,
    ...(handle ? { login_hint: handle } : {})
  }).toString();
  return url.href;
}

/** The SDK checks issuer, route, state, duplicates and mutually exclusive code/error. */
export function callbackCode(flow: { redirectUri: string; state: string }, value: unknown) {
  if (typeof value !== 'string' || !isOAuthCallback({ ...flow, origin: serverOrigin }, value))
    return null;
  const query = new URL(value).searchParams;
  if (query.get('error') === 'access_denied') return 'denied' as const;
  const code = query.get('code');
  return code ? { code } : null;
}
