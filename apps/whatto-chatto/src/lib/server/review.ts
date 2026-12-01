// The review stamp. A hand-written page (the overview or a chapter) explains
// what its records decide. When a record changes, the page can become wrong
// and nothing else shows it. Thus each page stores the hash of each record that
// it names, taken when a person or an agent last compared the page with the
// records. `review.test.ts` fails when a stored hash is not the current hash.
import lock from '../../content/review-lock.json';
import { TOUR_REFS } from '../tour';
import { chapterRecordIds } from './deep-dives';
import { recordBodyHash } from './records';

/** The stamp of one page. */
export interface ReviewStamp {
  /** The date of the review, as `YYYY-MM-DD`. */
  reviewed: string;
  /** The hash of each record that the page names, by record ID. */
  records: Record<string, string>;
}

/** The stamps of all pages. The key is `overview` or the slug of a chapter. */
export type ReviewLock = Record<string, ReviewStamp>;

/** The key of the overview page in the lock. */
export const OVERVIEW = 'overview';

/** The stamps in `src/content/review-lock.json`. */
export const reviewLock: ReviewLock = lock;

/** Returns the IDs of the records that each page names now. */
export const reviewTargets = (): Record<string, string[]> => ({
  [OVERVIEW]: TOUR_REFS,
  ...chapterRecordIds()
});

/** Returns the current hash of each record that a page names, in ID order. */
export function currentHashes(ids: string[]): Record<string, string> {
  return Object.fromEntries([...ids].sort().map((id) => [id, recordBodyHash(id) ?? 'missing']));
}

/**
 * Returns one line for each difference between the stamps and the records.
 * An empty list means that each page was reviewed against the current records.
 */
export function staleReviews(stamps: ReviewLock = reviewLock): string[] {
  const targets = reviewTargets();
  const lines: string[] = [];
  for (const [page, ids] of Object.entries(targets)) {
    const stamp = stamps[page];
    if (!stamp) {
      lines.push(`${page}: has no review stamp`);
      continue;
    }
    const current = currentHashes(ids);
    for (const [id, hash] of Object.entries(current)) {
      if (!(id in stamp.records)) lines.push(`${page}: names ${id} after its last review`);
      else if (stamp.records[id] !== hash)
        lines.push(`${page}: ${id} changed after its last review`);
    }
    for (const id of Object.keys(stamp.records)) {
      if (!(id in current)) lines.push(`${page}: no longer names ${id}`);
    }
  }
  for (const page of Object.keys(stamps)) {
    if (!(page in targets)) lines.push(`${page}: has a review stamp but is not a page`);
  }
  return lines;
}

/**
 * Returns the lock with new stamps for the given pages. `all` selects each
 * page. Stamps of pages that no longer exist are removed.
 */
export function stamp(pages: string[], today: string, stamps: ReviewLock = reviewLock): ReviewLock {
  const targets = reviewTargets();
  const unknown = pages.filter((page) => page !== 'all' && !(page in targets));
  if (unknown.length) throw new Error(`No such page: ${unknown.join(', ')}`);
  return Object.fromEntries(
    Object.entries(targets).map(([page, ids]) => [
      page,
      pages.includes('all') || pages.includes(page) || !stamps[page]
        ? { reviewed: today, records: currentHashes(ids) }
        : stamps[page]
    ])
  );
}
