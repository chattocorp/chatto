import type { RegisteredServer } from '@chatto/client/server/registry';

/**
 * Whether the route of a remote server shows `ServerSignedOut` in place of
 * the server chrome.
 *
 * - A server without a session always shows the view.
 * - A server whose session the server rejected shows the view only while no
 *   chat data is loaded, for example after a page load. With retained data,
 *   the chrome stays visible and `AuthStatusNotice` offers to reconnect.
 *
 * The origin never shows the view. Without a session, its private routes
 * redirect to `/login`. Server information remains public. During
 * reauthentication, the origin keeps the chrome and the reconnect notice.
 */
export function showsServerSignedOut(
  server: Pick<RegisteredServer, 'token' | 'reauthRequiredAt'>,
  { isOrigin, hasDisplayableView }: { isOrigin: boolean; hasDisplayableView: boolean }
): boolean {
  if (isOrigin) return false;
  if (server.reauthRequiredAt !== null) return !hasDisplayableView;
  return server.token === null;
}
