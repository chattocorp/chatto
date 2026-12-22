import { redirect } from '@sveltejs/kit';
import { resolve } from '$app/paths';
import { serverConfig } from '$lib/frontendConfig';
import { serverIdToSegment } from '$lib/navigation';
import { findServerByUrl, firstAuthenticatedServerId } from '$lib/serverCatalogue';

/** Skip the Directory on all locked entry routes, including the Directory itself. */
export function redirectIfServersLocked(): void {
  if (!serverConfig.locked) return;
  const id = firstAuthenticatedServerId() ?? findServerByUrl(serverConfig.origins[0])?.id;
  // A single-label host such as `servers` can also name a top-level chat page.
  if (id) redirect(302, resolve('/chat/[serverId]/overview', { serverId: serverIdToSegment(id) }));
}
