// The deep-dive chapters: the hand-written explanations of this site. Each
// chapter is a Markdown file in `src/content/deep-dives/`. Its file name gives
// its position and its address: `02-the-log-of-facts.md` is chapter 2 at
// `/deep-dives/the-log-of-facts`.
import { render, type Heading } from './markdown';
import { findRecord, recordIds, type RecordSummary } from './records';

const DIRECTORY = 'apps/whatto-chatto/src/content/deep-dives';
const FILES = import.meta.glob<string>('../../content/deep-dives/*.md', {
  query: '?raw',
  import: 'default',
  eager: true
});

/** The data of a chapter that lists and links need. */
export interface DeepDiveSummary {
  /** The address of the chapter, for example `the-log-of-facts`. */
  slug: string;
  /** The position of the chapter, from 1. */
  number: number;
  title: string;
  /** One sentence that says what the chapter explains. */
  summary: string;
  /** An Iconify class, for example `icon-[lucide--scroll-text]`. */
  icon: string;
  /** The approximate time to read the chapter, in minutes. */
  minutes: number;
}

/** A chapter with its rendered text. */
export interface DeepDive extends DeepDiveSummary {
  /** The path of the Markdown file from the repository root. */
  source: string;
  html: string;
  headings: Heading[];
  /** The records that the chapter names, in the order of their first mention. */
  records: RecordSummary[];
  previous: DeepDiveSummary | null;
  next: DeepDiveSummary | null;
}

/** The parts of a chapter file. */
export interface ChapterParts {
  fields: Record<string, string>;
  body: string;
}

/**
 * Splits a chapter file into its frontmatter fields and its body. The
 * frontmatter is a block of `key: value` lines between two `---` lines.
 */
export function splitChapter(text: string): ChapterParts {
  const match = text.match(/^---\n([\s\S]*?)\n---\n?/);
  if (!match) return { fields: {}, body: text };
  const fields = Object.fromEntries(
    match[1]
      .split('\n')
      .map((line) => line.match(/^(\w+):\s*(.*)$/))
      .filter((found) => found !== null)
      .map(([, key, value]) => [key, value.trim()])
  );
  return { fields, body: text.slice(match[0].length) };
}

const RECORD_ID = /\b((?:ADR|FDR)-\d{3})\b/g;
const WORDS_PER_MINUTE = 200;

interface Loaded extends DeepDiveSummary {
  source: string;
  body: string;
  recordIds: string[];
}

/**
 * Reads one chapter. It throws when the frontmatter is not complete, or when
 * the chapter names a record that does not exist or that a later record
 * replaced. The build then stops, so a chapter cannot give a replaced decision
 * as the reason for current behavior.
 */
export function loadChapter(file: string, text: string): Loaded {
  const name = file.match(/(\d+)-([a-z0-9-]+)\.md$/);
  if (!name) throw new Error(`${file}: name a chapter file like "02-the-log-of-facts.md".`);
  const { fields, body } = splitChapter(text);
  for (const key of ['title', 'summary', 'icon']) {
    if (!fields[key]) throw new Error(`${file}: the frontmatter has no "${key}".`);
  }
  const cited = [...new Set([...body.matchAll(RECORD_ID)].map((match) => match[1]))];
  for (const id of cited) {
    const record = findRecord(id);
    if (!record) throw new Error(`${file}: names ${id}, but there is no such record.`);
    if (record.tone === 'retired') {
      throw new Error(`${file}: names ${id}, but its status is "${record.status}".`);
    }
  }
  return {
    slug: name[2],
    number: Number(name[1]),
    title: fields.title,
    summary: fields.summary,
    icon: fields.icon,
    minutes: Math.max(1, Math.round(body.split(/\s+/).length / WORDS_PER_MINUTE)),
    source: `${DIRECTORY}/${file.split('/').pop()}`,
    body,
    recordIds: cited
  };
}

const LOADED = Object.entries(FILES)
  .map(([file, text]) => loadChapter(file, text))
  .sort((a, b) => a.number - b.number);

const summary = ({ slug, number, title, summary, icon, minutes }: Loaded): DeepDiveSummary => ({
  slug,
  number,
  title,
  summary,
  icon,
  minutes
});

/** Every chapter, in reading order. */
export const deepDives: DeepDiveSummary[] = LOADED.map(summary);

/** The second-level headings of each chapter, by slug. The search index uses them. */
export const deepDiveHeadings = (): Record<string, Heading[]> =>
  Object.fromEntries(LOADED.map((chapter) => [chapter.slug, getDeepDive(chapter.slug)!.headings]));

/** Returns the rendered chapter, or null when no chapter has this slug. */
export function getDeepDive(slug: string): DeepDive | null {
  const position = LOADED.findIndex((chapter) => chapter.slug === slug);
  if (position < 0) return null;
  const chapter = LOADED[position];
  const neighbour = (other: Loaded | undefined) => (other ? summary(other) : null);
  return {
    ...summary(chapter),
    source: chapter.source,
    ...render(chapter.body, { source: chapter.source, recordIds }),
    records: chapter.recordIds.map((id) => findRecord(id)!),
    previous: neighbour(LOADED[position - 1]),
    next: neighbour(LOADED[position + 1])
  };
}

/** The IDs of the records that each chapter names, by slug. The review stamp uses them. */
export const chapterRecordIds = (): Record<string, string[]> =>
  Object.fromEntries(LOADED.map((chapter) => [chapter.slug, chapter.recordIds]));
