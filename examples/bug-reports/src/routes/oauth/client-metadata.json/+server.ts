import { json } from '@sveltejs/kit';
import { appOrigin } from '$lib/config';
import { metadata } from '$lib/oauth';

export const prerender = true;

/** Generate the public JSON file at build time. */
export function GET() {
  return json(metadata(appOrigin));
}
