import { describe, expect, it } from 'vitest';
import { deepDives, getDeepDive, loadChapter, splitChapter } from './deep-dives';

const chapter = (body: string) =>
  `---\ntitle: A title\nsummary: A summary.\nicon: icon-[lucide--box]\n---\n\n${body}`;

describe('splitChapter', () => {
  it('separates the frontmatter from the body', () => {
    expect(splitChapter(chapter('Text.'))).toEqual({
      fields: { title: 'A title', summary: 'A summary.', icon: 'icon-[lucide--box]' },
      body: '\nText.'
    });
  });
});

describe('loadChapter', () => {
  it('takes the position and the address from the file name', () => {
    const loaded = loadChapter('../content/deep-dives/02-the-log.md', chapter('See ADR-034.'));
    expect(loaded).toMatchObject({ number: 2, slug: 'the-log', recordIds: ['ADR-034'] });
  });

  it('rejects a chapter without complete frontmatter', () => {
    expect(() => loadChapter('01-x.md', 'Text.')).toThrow(/no "title"/);
  });

  it('rejects a record that does not exist', () => {
    expect(() => loadChapter('01-x.md', chapter('See ADR-000.'))).toThrow(/no such record/);
  });

  it('rejects a superseded record', () => {
    // ADR-003 selected GraphQL. ADR-042 replaced it.
    expect(() => loadChapter('01-x.md', chapter('See ADR-003.'))).toThrow(/Superseded/);
  });
});

// These tests read the real chapters.
describe('the chapters of the site', () => {
  it('have consecutive numbers', () => {
    expect(deepDives.map((item) => item.number)).toEqual(deepDives.map((_, i) => i + 1));
  });

  it('name records and have a "Read the code" section', () => {
    for (const { slug } of deepDives) {
      const page = getDeepDive(slug)!;
      expect(page.records.length, slug).toBeGreaterThan(0);
      expect(page.headings.at(-1)?.text, slug).toBe('Read the code');
    }
  });
});
