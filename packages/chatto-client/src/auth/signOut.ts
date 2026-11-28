import type { RegisteredServer } from '../server/registry.js';
import { browserCookieAuthenticationHeaders } from './authenticationMode.js';
import { csrfFetch } from './csrf.js';

export const SIGN_OUT_TIMEOUT_MS = 5000;

export class ServerLogoutRejectedError extends Error {
  constructor(readonly status: number) {
    super(`Server rejected logout with HTTP ${status}`);
    this.name = 'ServerLogoutRejectedError';
  }
}

let explicitSignOutRedirectInProgress = false;

function logoutUrl(server: RegisteredServer): string {
  return new URL('/auth/logout', server.url).toString();
}

function withSignOutTimeout<T>(request: (signal: AbortSignal) => Promise<T>): Promise<T> {
  const controller = new AbortController();
  const timeoutId = setTimeout(() => controller.abort(), SIGN_OUT_TIMEOUT_MS);
  return request(controller.signal).finally(() => clearTimeout(timeoutId));
}

/**
 * Requests server-side logout for a registered server.
 * `allSessions` revokes every session and OAuth authorization of this user on
 * that server. Offer it only when discovery advertises `allSessionsSignOut`;
 * older servers ignore the field. Omission preserves the existing wire request.
 *
 * The promise rejects for transport failures and non-success responses. Each
 * caller decides whether it can safely continue with local cleanup.
 */
export async function signOutServer(
  server: RegisteredServer,
  isOriginServer: boolean,
  options: { allSessions?: boolean } = {},
  signal?: AbortSignal
): Promise<Response> {
  const headers: Record<string, string> = {};
  if (server.token) headers.Authorization = `Bearer ${server.token}`;
  if (server.refreshToken || options.allSessions) headers['Content-Type'] = 'application/json';
  const body =
    server.refreshToken || options.allSessions
      ? JSON.stringify({
          ...(server.refreshToken ? { refreshToken: server.refreshToken } : {}),
          ...(options.allSessions ? { allSessions: true } : {})
        })
      : undefined;

  if (isOriginServer) {
    headers['Content-Type'] = 'application/json';
    Object.assign(headers, browserCookieAuthenticationHeaders);
    const response = await withSignOutTimeout((timeoutSignal) =>
      csrfFetch('/auth/browser/logout', {
        method: 'POST',
        headers,
        body: body ?? '{}',
        signal: signal ? AbortSignal.any([signal, timeoutSignal]) : timeoutSignal
      })
    );
    if (!response.ok) throw new ServerLogoutRejectedError(response.status);
    return response;
  }

  const response = await withSignOutTimeout((timeoutSignal) =>
    fetch(logoutUrl(server), {
      method: 'POST',
      redirect: 'error',
      credentials: 'omit',
      headers,
      body,
      signal: signal ? AbortSignal.any([signal, timeoutSignal]) : timeoutSignal
    })
  );
  if (!response.ok) throw new ServerLogoutRejectedError(response.status);
  return response;
}

export async function signOutServers(
  servers: RegisteredServer[],
  isOriginServer: (serverId: string) => boolean
): Promise<void> {
  await Promise.all(
    servers.map((server) => signOutServer(server, isOriginServer(server.id)).catch(() => undefined))
  );
}

export function isExplicitSignOutRedirectInProgress(): boolean {
  return explicitSignOutRedirectInProgress;
}

export function beginExplicitSignOutRedirect(): void {
  explicitSignOutRedirectInProgress = true;
}

export function cancelExplicitSignOutRedirect(): void {
  explicitSignOutRedirectInProgress = false;
}
