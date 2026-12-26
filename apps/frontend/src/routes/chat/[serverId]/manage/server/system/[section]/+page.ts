import { redirect, error } from '@sveltejs/kit';
import { resolve } from '$app/paths';
import type { PageLoad } from './$types';

/** Preserve bookmarks from the former tab routes. */
const targets = new Map([
  ['resources', 'storage'],
  ['streams', 'storage'],
  ['diagnostics', 'diagnostics'],
  ['workers', 'workers'],
  ['projections', 'projections'],
  ['livekit', 'voice_calls']
]);
export const load: PageLoad = ({ params }) => {
  const target = targets.get(params.section);
  if (!target) error(404);
  redirect(
    308,
    resolve('/chat/[serverId]/manage/server/system', { serverId: params.serverId }) +
      '#system-' +
      target
  );
};
