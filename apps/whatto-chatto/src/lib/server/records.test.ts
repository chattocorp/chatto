import { describe, expect, it } from 'vitest';
import { getRecord, parseIndex, records, splitRecord, toneOf } from './records';

describe('parseIndex', () => {
  it('reads the rows of the record table', () => {
    const index = parseIndex(
      [
        '| #  | Decision | Status | Date |',
        '| -- | -------- | ------ | ---- |',
        '| [ADR-001](ADR-001-x.md) | Use `NATS` | Partially superseded | 2026-03-01 |'
      ].join('\n')
    );
    expect([...index]).toEqual([
      ['ADR-001', { title: 'Use `NATS`', status: 'Partially superseded', date: '2026-03-01' }]
    ]);
  });
});

describe('toneOf', () => {
  it('separates current records from history', () => {
    expect(toneOf('Accepted')).toBe('current');
    expect(toneOf('Active')).toBe('current');
    expect(toneOf('Beta')).toBe('trial');
    expect(toneOf('Experimental')).toBe('trial');
    expect(toneOf('Partially superseded')).toBe('partial');
    expect(toneOf('Superseded')).toBe('retired');
    expect(toneOf('Something new')).toBe('unknown');
  });
});

describe('splitRecord', () => {
  it('separates the heading, the fields, and the body', () => {
    const parts = splitRecord(
      [
        '# ADR-034: Single Stream',
        '',
        '**Date:** 2026-04-01',
        '**Status:** Accepted. A later record',
        'changed one part.',
        '',
        'A preamble.',
        '',
        '## Context',
        '',
        'Text.'
      ].join('\n')
    );
    expect(parts.heading).toBe('Single Stream');
    expect([...parts.fields]).toEqual([
      ['Date', '2026-04-01'],
      ['Status', 'Accepted. A later record changed one part.']
    ]);
    expect(parts.body).toBe('A preamble.\n\n## Context\n\nText.');
  });
});

// These tests read the real records. They fail when a record and its index
// row do not agree, which is a defect in `docs/`, not in the site.
describe('the records of the repository', () => {
  it('finds ADRs and FDRs', () => {
    expect(records.filter((record) => record.kind === 'adr').length).toBeGreaterThan(100);
    expect(records.filter((record) => record.kind === 'fdr').length).toBeGreaterThan(50);
  });

  it('knows the status of every record', () => {
    expect(
      records.filter((record) => record.tone === 'unknown').map((record) => record.id)
    ).toEqual([]);
  });

  it('renders a record with links to other records', () => {
    const record = getRecord('ADR-033');
    expect(record?.html).toMatch(/href="\/records\/(ADR|FDR)-\d+/);
    expect(record?.mentionedBy.length).toBeGreaterThan(0);
    expect(getRecord('ADR-000')).toBeNull();
  });
});
