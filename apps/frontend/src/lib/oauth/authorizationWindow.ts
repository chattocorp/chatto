/** SvelteKit launch route and optional desktop window events. */
import { resolve } from '$app/paths';
import {
  openAuthorizationWindow as openWindow,
  type AuthorizationWindowOptions
} from '@chatto/client/auth/authorizationWindow';
export {
  authorizationWindowFeatures,
  authorizationLaunchStorageKey,
  readAuthorizationLaunchTarget
} from '@chatto/client/auth/authorizationWindow';

export function authorizationWindowOptions(): AuthorizationWindowOptions {
  return {
    launchUrl: resolve('/servers/authorize'),
    onWindowClosed: window.chattoDesktop?.onAuthorizationWindowClosed
  };
}

export function openAuthorizationWindow(target: string, features: string) {
  return openWindow(target, features, authorizationWindowOptions());
}

/**
 * Replace the launch page with its target. Replacement keeps the launch page
 * out of history, so Back from the target does not return to it.
 */
export function replaceLaunchPage(target: string): void {
  window.location.replace(target);
}
