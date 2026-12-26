import { redirect } from '@sveltejs/kit';
import { resolve } from '$app/paths';
import { systemSectionRoutes } from '../systemSections';
import type { PageLoad } from './$types';

/** Keep saved links to the old storage view working. */
export const load: PageLoad = ({ params }) => {
  redirect(308, resolve(systemSectionRoutes.resources, { serverId: params.serverId }));
};
