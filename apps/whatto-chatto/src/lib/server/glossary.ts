// The glossary of Chatto, read from `docs/GLOSSARY.md` at build time.
import { render, renderInline, type RenderContext } from './markdown';
import { recordIds } from './records';
import { slug } from '../slug';

const SOURCE = 'docs/GLOSSARY.md';
const FILES = import.meta.glob<string>('../../../../../docs/GLOSSARY.md', {
  query: '?raw',
  import: 'default',
  eager: true
});

/** One term and its definition. */
export interface GlossaryEntry {
  /** The anchor of the entry on the glossary page. */
  id: string;
  /** The term as plain text. */
  term: string;
  termHtml: string;
  html: string;
}

/** A section of the glossary, for example "Backend". */
export interface GlossarySection {
  id: string;
  title: string;
  /** The text of the section that is not an entry. */
  introHtml: string;
  entries: GlossaryEntry[];
}

const ENTRY = /^\*\*(.+?)\*\*\s+—\s+/;

/**
 * Reads the sections and the entries of the glossary. An entry is a paragraph
 * that starts with the term in bold and a dash. The text before the first
 * section is for maintainers, and the site does not show it.
 */
export function parseGlossary(text: string, ctx: RenderContext): GlossarySection[] {
  const seen = new Map<string, number>();
  const unique = (base: string) => {
    const count = seen.get(base) ?? 0;
    seen.set(base, count + 1);
    return count ? `${base}-${count}` : base;
  };
  return text
    .split(/^## /m)
    .slice(1)
    .map((section) => {
      const [title, ...paragraphs] = section.split(/\n{2,}/);
      const intro: string[] = [];
      const entries: GlossaryEntry[] = [];
      for (const paragraph of paragraphs) {
        const match = paragraph.match(ENTRY);
        if (!match) {
          if (paragraph.trim()) intro.push(paragraph);
          continue;
        }
        const term = match[1].replace(/[`*_]/g, '');
        entries.push({
          id: unique(slug(term)),
          term,
          termHtml: renderInline(match[1], ctx),
          html: renderInline(paragraph.slice(match[0].length).replace(/\n/g, ' '), ctx)
        });
      }
      return {
        id: unique(slug(title)),
        title: title.trim(),
        introHtml: render(intro.join('\n\n'), ctx).html,
        entries
      };
    });
}

/** The glossary of the repository. */
export const glossary: GlossarySection[] = parseGlossary(Object.values(FILES)[0] ?? '', {
  source: SOURCE,
  recordIds
});
