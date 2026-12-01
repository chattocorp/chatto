import { error } from '@sveltejs/kit';
import { DEMOS } from '$lib/design/demos';

/** The build makes one page for each demo. */
export const entries = () => Object.keys(DEMOS).map((demo) => ({ demo }));

export function load({ params }) {
  if (!(params.demo in DEMOS)) error(404, `There is no demo "${params.demo}".`);
  return { demo: params.demo };
}
