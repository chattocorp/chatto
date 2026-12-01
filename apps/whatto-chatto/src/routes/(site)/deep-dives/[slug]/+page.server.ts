import { error } from '@sveltejs/kit';
import { deepDives, getDeepDive } from '$lib/server/deep-dives';
import { reviewLock } from '$lib/server/review';

/** The build makes one page for each chapter. */
export const entries = () => deepDives.map(({ slug }) => ({ slug }));

export function load({ params }) {
  const chapter = getDeepDive(params.slug);
  if (!chapter) error(404, `There is no chapter "${params.slug}".`);
  return { chapter, total: deepDives.length, reviewed: reviewLock[chapter.slug]?.reviewed ?? null };
}
