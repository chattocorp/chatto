import { error } from '@sveltejs/kit';
import { getRecord, recordIds } from '$lib/server/records';

/** The build makes one page for each record. */
export const entries = () => [...recordIds].map((id) => ({ id }));

export function load({ params }) {
  const record = getRecord(params.id);
  if (!record) error(404, `There is no record ${params.id}.`);
  return { record };
}
