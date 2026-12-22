import { redirect } from '@sveltejs/kit';
import { resolve } from '$app/paths';
import { dev } from '$app/environment';
import { handoffHost } from '$lib/serverUrl';
import { segmentToServerId } from '$lib/navigation';
import { serverLandingPath } from '$lib/navigation/serverLanding';
import { serverConfig } from '$lib/frontendConfig';
import type { PageLoad } from './$types';

/** Open a saved server, or show the consent card before discovering a new one. */
export const load: PageLoad = async ({ params, url, parent }) => {
  // The root layout restores saved registrations before lookup.
  await parent();
  const host = handoffHost(params.serverId, dev);
  const serverId = segmentToServerId(host?.hostname ?? params.serverId);
  if (!serverId) {
    if (params.serverId === '-' && !serverConfig.locked) redirect(302, resolve('/login'));
    return { origin: host?.origin ?? null };
  }
  redirect(302, `${serverLandingPath(serverId)}${url.search}`);
};
