// The decision records of Chatto: Architecture Decision Records (ADRs) and
// Feature Decision Records (FDRs). The site reads them from `docs/adr/` and
// `docs/fdr/` at build time. The two `INDEX.md` files are the authority for
// the title, the status, and the date of a record.
import { createHash } from 'node:crypto';
import { render, renderInline, type Heading, type RenderContext } from './markdown';

const FILES = import.meta.glob<string>(
  ['../../../../../docs/adr/*.md', '../../../../../docs/fdr/*.md'],
  { query: '?raw', import: 'default', eager: true }
);

/** An ADR is an architecture decision. An FDR describes one feature. */
export type RecordKind = 'adr' | 'fdr';

/**
 * What a status means for a reader.
 *
 * - `current`: the record describes Chatto as it is.
 * - `trial`: the record describes something experimental, in beta, proposed, or planned.
 * - `partial`: a later record replaced a part of this record.
 * - `retired`: a later record replaced this record. It is history.
 * - `unknown`: the index gives no status that the site knows.
 */
export type Tone = 'current' | 'trial' | 'partial' | 'retired' | 'unknown';

/** The data of a record that lists and links need. */
export interface RecordSummary {
  /** For example `ADR-033`. */
  id: string;
  kind: RecordKind;
  /** The title as plain text. */
  title: string;
  /** The title as HTML. A title can contain inline code. */
  titleHtml: string;
  /** The status as the index writes it, for example `Partially superseded`. */
  status: string;
  tone: Tone;
  /** The decision date of an ADR, or the last review date of an FDR. */
  date: string;
}

/** A line such as `**Supersedes:** ADR-004` from the head of a record. */
export interface RecordField {
  key: string;
  html: string;
}

/** A record with its rendered text. */
export interface RecordPage extends RecordSummary {
  /** The path of the Markdown file from the repository root. */
  source: string;
  /** The status line of the record when it says more than the status word. */
  statusNote: string | null;
  fields: RecordField[];
  html: string;
  headings: Heading[];
  /** The other records that name this record. */
  mentionedBy: RecordSummary[];
  previous: RecordSummary | null;
  next: RecordSummary | null;
}

/** One row of an `INDEX.md` table. */
export interface IndexRow {
  title: string;
  status: string;
  date: string;
}

const INDEX_ROW =
  /^\|\s*\[((?:ADR|FDR)-\d+)\]\([^)]+\)\s*\|\s*(.+?)\s*\|\s*([^|]+?)\s*\|\s*([^|]+?)\s*\|$/gm;

/** Reads the record table of an `INDEX.md` file. */
export function parseIndex(text: string): Map<string, IndexRow> {
  return new Map(
    [...text.matchAll(INDEX_ROW)].map(([, id, title, status, date]) => [
      id,
      { title, status, date }
    ])
  );
}

/** Gives the meaning of a status for a reader. */
export function toneOf(status: string, kind: RecordKind): Tone {
  // A deprecated product feature still works until it is retired.
  if (kind === 'fdr' && /^deprecated/i.test(status)) return 'current';
  if (/^(accepted|active|completed)/i.test(status)) return 'current';
  if (/^(experimental|beta|proposed|planned)/i.test(status)) return 'trial';
  if (/^partially superseded/i.test(status)) return 'partial';
  if (/^(superseded|rejected|retired|deprecated)/i.test(status)) return 'retired';
  return 'unknown';
}

/** The parts of a record file. */
export interface RecordParts {
  /** The first-level heading without the record ID. */
  heading: string;
  /** The `**Key:** value` lines between the heading and the first section. */
  fields: Map<string, string>;
  /** The text of the record without the heading and the fields. */
  body: string;
}

const FIELD = /^\*\*([^*:]+):\*\*\s*/;

/**
 * Splits a record file into its heading, its fields, and its body. A field
 * value can continue on the lines that follow it.
 */
export function splitRecord(text: string): RecordParts {
  const heading = text.match(/^#\s+(.+)$/m)?.[1].replace(/^(?:ADR|FDR)-\d+:\s*/, '') ?? '';
  const rest = text.replace(/^#\s+.+\n/, '');
  const sectionStart = rest.search(/^##\s/m);
  const head = sectionStart < 0 ? rest : rest.slice(0, sectionStart);
  const fields = new Map<string, string>();
  const preamble: string[] = [];
  for (const paragraph of head.split(/\n{2,}/).map((part) => part.trim())) {
    if (!FIELD.test(paragraph)) {
      if (paragraph) preamble.push(paragraph);
      continue;
    }
    let key = '';
    for (const line of paragraph.split('\n')) {
      const match = line.match(FIELD);
      if (match) {
        key = match[1];
        fields.set(key, line.slice(match[0].length).trim());
      } else {
        fields.set(key, `${fields.get(key)} ${line.trim()}`);
      }
    }
  }
  const sections = sectionStart < 0 ? '' : rest.slice(sectionStart).trim();
  return { heading, fields, body: [...preamble, sections].filter(Boolean).join('\n\n') };
}

const sourceOf = (key: string) => key.replace(/^(?:\.\.\/)+/, '');
const numberOf = (id: string) => Number(id.slice(4));

interface Loaded extends RecordSummary {
  source: string;
  parts: RecordParts;
  text: string;
}

function load(): Loaded[] {
  const index = new Map<string, IndexRow>();
  const sources = new Map<string, string>();
  for (const [key, text] of Object.entries(FILES)) {
    if (key.endsWith('/INDEX.md')) for (const row of parseIndex(text)) index.set(...row);
    else sources.set(sourceOf(key), text);
  }
  const ids = new Set([...sources.keys()].map((source) => source.match(/(?:ADR|FDR)-\d+/)![0]));
  return [...sources]
    .map(([source, text]) => {
      const id = source.match(/(?:ADR|FDR)-\d+/)![0];
      const parts = splitRecord(text);
      const row = index.get(id);
      const title = row?.title ?? parts.heading;
      const status = row?.status ?? 'Unknown';
      const kind: RecordKind = id.startsWith('ADR') ? 'adr' : 'fdr';
      return {
        id,
        kind,
        title: title.replace(/`/g, ''),
        titleHtml: renderInline(title, { source, recordIds: new Set() }),
        status,
        tone: toneOf(status, kind),
        date: row?.date ?? '',
        source,
        parts,
        text
      };
    })
    .filter((record) => ids.has(record.id))
    .sort((a, b) => a.kind.localeCompare(b.kind) || numberOf(a.id) - numberOf(b.id));
}

const LOADED = load();
const BY_ID = new Map(LOADED.map((record) => [record.id, record]));
const RECORD_IDS: ReadonlySet<string> = new Set(BY_ID.keys());

const summary = ({ id, kind, title, titleHtml, status, tone, date }: Loaded): RecordSummary => ({
  id,
  kind,
  title,
  titleHtml,
  status,
  tone,
  date
});

// The records of Authling and Runling have their own numbering. A link to
// one of them is not a mention of a Chatto record.
const MENTION = /(?<!(?:authling|runling)\/docs\/adr\/)\b((?:ADR|FDR)-\d{3})\b/g;

/** For each record, the records that name it. */
const MENTIONED_BY = new Map<string, Loaded[]>();
for (const record of LOADED) {
  const mentioned = new Set([...record.text.matchAll(MENTION)].map((match) => match[1]));
  mentioned.delete(record.id);
  for (const id of mentioned) {
    if (BY_ID.has(id)) MENTIONED_BY.set(id, [...(MENTIONED_BY.get(id) ?? []), record]);
  }
}

/** Returns the summary of a record, or null when no record has this ID. */
export function findRecord(id: string): RecordSummary | null {
  const record = BY_ID.get(id);
  return record ? summary(record) : null;
}

/**
 * Returns a short hash of the text of a record, or null when no record has
 * this ID. The hash does not include the heading or the fields, so a new
 * review date in a record does not change it.
 */
export function recordBodyHash(id: string): string | null {
  const record = BY_ID.get(id);
  if (!record) return null;
  return createHash('sha256').update(record.parts.body).digest('hex').slice(0, 12);
}

/** Every record, ADRs first, each kind in number order. */
export const records: RecordSummary[] = LOADED.map(summary);

/** The IDs of the records that have a page. */
export const recordIds = RECORD_IDS;

/** Returns the rendered record, or null when no record has this ID. */
export function getRecord(id: string): RecordPage | null {
  const record = BY_ID.get(id);
  if (!record) return null;
  const ctx: RenderContext = { source: record.source, recordIds: RECORD_IDS };
  const { fields, body } = record.parts;
  const statusLine = fields.get('Status');
  const sameKind = LOADED.filter((other) => other.kind === record.kind);
  const position = sameKind.indexOf(record);
  const neighbour = (other: Loaded | undefined) => (other ? summary(other) : null);
  return {
    ...summary(record),
    source: record.source,
    statusNote:
      statusLine && statusLine.replace(/\.$/, '') !== record.status
        ? renderInline(statusLine, ctx)
        : null,
    fields: [...fields]
      .filter(([key]) => key !== 'Status')
      .map(([key, value]) => ({ key, html: renderInline(value, ctx) })),
    ...render(body, ctx),
    mentionedBy: (MENTIONED_BY.get(id) ?? []).map(summary),
    previous: neighbour(sameKind[position - 1]),
    next: neighbour(sameKind[position + 1])
  };
}
