import { redirect } from '@sveltejs/kit';
import { serverConfig } from '$lib/frontendConfig';
import { serverLandingPath } from './serverLanding';
import { findServerByUrl, firstAuthenticatedServerId } from '$lib/serverCatalogue';

/** Skip the Directory on all locked entry routes, including the Directory itself. */
export function redirectIfServersLocked(): void {
  if (!serverConfig.locked) return;
  const id = firstAuthenticatedServerId() ?? findServerByUrl(serverConfig.origins[0])?.id;
  if (id) redirect(302, serverLandingPath(id));
}
