import { describe, expect, it } from 'vitest';
import { glossary, parseGlossary } from './glossary';

const ctx = { source: 'docs/GLOSSARY.md', recordIds: new Set(['ADR-001']) };

describe('parseGlossary', () => {
  it('reads sections, entries, and section text', () => {
    const [section] = parseGlossary(
      [
        '# Glossary',
        '',
        'For maintainers.',
        '',
        '## Backend',
        '',
        'Infrastructure words.',
        '',
        '**JetStream** — The persistence layer. See [ADR-001](adr/ADR-001-x.md).',
        '',
        '**`EVT`** — The event stream.'
      ].join('\n'),
      ctx
    );
    expect(section.title).toBe('Backend');
    expect(section.introHtml).toContain('Infrastructure words.');
    expect(section.entries.map((entry) => [entry.id, entry.term])).toEqual([
      ['jetstream', 'JetStream'],
      ['evt', 'EVT']
    ]);
    expect(section.entries[0].html).toContain('href="/records/ADR-001"');
  });
});

describe('the glossary of the repository', () => {
  it('has entries in every section', () => {
    expect(glossary.length).toBeGreaterThan(0);
    for (const section of glossary) expect(section.entries.length).toBeGreaterThan(0);
  });
});
