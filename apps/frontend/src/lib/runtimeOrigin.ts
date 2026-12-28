import { Capacitor } from '@capacitor/core';
import { isBackendCapableOrigin } from '@chatto/client/util/runtimeOrigin';

/**
 * Whether the page origin can also host a Chatto server.
 *
 * The native mobile shells serve the bundled frontend from their own origin.
 * The Android shell uses `https://localhost`, which has a web protocol but
 * never hosts a server. Use this helper, not the client check, in the
 * bundled frontend.
 */
export function originCanHostServer(url: Pick<URL, 'protocol'>): boolean {
  return isBackendCapableOrigin(url) && !Capacitor.isNativePlatform();
}
