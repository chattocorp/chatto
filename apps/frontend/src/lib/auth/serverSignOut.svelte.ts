/**
 * The frontend's sign-out command for one server. The Server Gutter menu, the
 * sidebar server menu, and the settings navigation share it, so each shows the
 * same progress state and lands on the same page afterwards.
 */

import { ServerLogoutRejectedError } from '@chatto/client/auth/signOut';
import { goto, pushState } from '$app/navigation';
import { resolve } from '$app/paths';
import { SvelteSet } from 'svelte/reactivity';
import { hardRedirectAfterSignOut } from '$lib/auth/signOutRedirect';
import { m } from '$lib/i18n/messages';
import { serverIdToSegment } from '$lib/navigation';
import { clientAccount } from '$lib/state/clientAccount';
import { toastError } from '$lib/utils/errorMessage';

/** Servers with a sign-out in progress in this tab. */
const signingOut = new SvelteSet<string>();

/** Whether this tab is signing out of `serverId`. Reactive. */
export function isSigningOut(serverId: string): boolean {
  return signingOut.has(serverId);
}

/**
 * Sign out of `serverId` and open the page that the client account selects.
 * A second call while one runs does nothing. A failure shows a toast.
 */
export async function signOutOfServer(
  serverId: string,
  options?: { allSessions?: boolean }
): Promise<void> {
  if (signingOut.has(serverId)) return;
  signingOut.add(serverId);
  try {
    const navigation = await clientAccount.signOutCurrentServer(serverId, options);
    if (!navigation) return;
    const href = navigation.serverId
      ? resolve('/chat/[serverId]', { serverId: serverIdToSegment(navigation.serverId) })
      : resolve('/');
    if (navigation.kind === 'hard') {
      hardRedirectAfterSignOut(href);
    } else {
      // Replace the confirmation entry so Back cannot reopen a completed sign-out.
      await goto(href, { replaceState: true });
    }
  } catch (error) {
    // HTTP rejection messages contain diagnostic status codes, so use the
    // localized fallback. Other errors go through the shared error policy.
    toastError(
      error instanceof ServerLogoutRejectedError ? undefined : error,
      options?.allSessions && error instanceof ServerLogoutRejectedError && error.status === 401
        ? m('chat.server_gutter.sign_out_all_auth_required')
        : m('chat.server_gutter.sign_out_failed')
    );
  } finally {
    signingOut.delete(serverId);
  }
}

/** Open the shared dialog to choose the sign-out scope for one server. */
export function confirmServerSignOut(serverId: string): void {
  pushState('', { modal: { type: 'serverSignOut', serverId } });
}
