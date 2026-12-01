import { describe, expect, it } from 'vitest';
import { TOUR_CHAPTERS, TOUR_REFS } from '../tour';
import { tourChapters, tourRecords } from './tour';

describe('tourRecords', () => {
  it('finds a current record for each reference of the overview', () => {
    expect(Object.keys(tourRecords())).toEqual(TOUR_REFS);
  });

  it('rejects a record that does not exist', () => {
    expect(() => tourRecords(['ADR-000'])).toThrow(/no such record/);
  });

  it('rejects a superseded record', () => {
    // ADR-003 selected GraphQL. ADR-042 replaced it.
    expect(() => tourRecords(['ADR-003'])).toThrow(/Superseded/);
  });
});

describe('tourChapters', () => {
  it('finds a chapter for each link of the overview', () => {
    expect(Object.keys(tourChapters())).toEqual(TOUR_CHAPTERS);
  });

  it('rejects a chapter that does not exist', () => {
    expect(() => tourChapters(['no-such-chapter'])).toThrow(/does not exist/);
  });
});
