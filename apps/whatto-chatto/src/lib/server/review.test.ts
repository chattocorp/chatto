import { writeFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { OVERVIEW, stamp, staleReviews } from './review';

// `pnpm review:stamp <page>` runs this file with WHATTO_STAMP set. It then
// writes new stamps and does not test. Vitest runs in the directory of the app.
const toStamp = process.env.WHATTO_STAMP;

describe.runIf(toStamp)('review:stamp', () => {
  it('writes the review stamps', () => {
    const today = new Date().toISOString().slice(0, 10);
    const next = stamp(toStamp!.split(',').filter(Boolean), today);
    writeFileSync('src/content/review-lock.json', `${JSON.stringify(next, null, 2)}\n`);
  });
});

// Stamps that agree with the records as they are now. The tests of the
// functions use them, so that only one test fails when a real record changes.
const fresh = () => stamp(['all'], '2020-01-01', {});

describe.skipIf(toStamp)('the review stamps', () => {
  it('agree with the records that the pages name', () => {
    // A failure here is not a defect in the site. A record changed, or a page
    // names a different set of records. Read the page and the record, correct
    // the page if it is wrong, then run `pnpm review:stamp <page>`.
    expect(staleReviews()).toEqual([]);
  });

  it('report a record that changed', () => {
    const changed = fresh();
    const [id] = Object.keys(changed[OVERVIEW].records);
    changed[OVERVIEW].records[id] = 'an-old-hash';
    expect(staleReviews(changed)).toEqual([`${OVERVIEW}: ${id} changed after its last review`]);
  });

  it('report a page without a stamp and a stamp without a page', () => {
    const { [OVERVIEW]: overview, ...rest } = fresh();
    expect(staleReviews({ ...rest, 'no-such-page': overview })).toEqual([
      `${OVERVIEW}: has no review stamp`,
      'no-such-page: has a review stamp but is not a page'
    ]);
  });

  it('stamp only the selected pages', () => {
    const old = fresh();
    const next = stamp([OVERVIEW], '2030-01-01', old);
    expect(next[OVERVIEW].reviewed).toBe('2030-01-01');
    const others = Object.entries(next).filter(([page]) => page !== OVERVIEW);
    expect(others.every(([page, value]) => value === old[page])).toBe(true);
    expect(() => stamp(['no-such-page'], '2030-01-01')).toThrow(/No such page/);
  });
});
