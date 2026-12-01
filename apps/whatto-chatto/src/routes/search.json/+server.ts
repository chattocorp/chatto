// The index of the command palette: the pages, the sections of the overview,
// every chapter and its sections, every record, and every glossary term. The build writes it to `search.json`.
import { json } from '@sveltejs/kit';
import { DESIGN_SECTIONS } from '$lib/design/tour';
import type { SearchEntry } from '$lib/search';
import { deepDiveHeadings, deepDives } from '$lib/server/deep-dives';
import { glossary } from '$lib/server/glossary';
import { records } from '$lib/server/records';
import { SECTIONS } from '$lib/tour';

export const prerender = true;

export function GET() {
  const headings = deepDiveHeadings();
  const entries: SearchEntry[] = [
    { href: '/', label: 'Overview', where: 'Page', kind: 'page' },
    { href: '/deep-dives', label: 'Deep dives', where: 'Page', kind: 'page' },
    { href: '/design-system', label: 'Design system', where: 'Page', kind: 'page' },
    ...DESIGN_SECTIONS.map((section) => ({
      href: `/design-system#${section.id}`,
      label: section.title,
      where: 'Design system',
      kind: 'section' as const
    })),
    { href: '/records', label: 'Records', where: 'Page', kind: 'page' },
    { href: '/glossary', label: 'Glossary', where: 'Page', kind: 'page' },
    ...SECTIONS.map((section) => ({
      href: `/#${section.id}`,
      label: section.label,
      where: 'Overview',
      kind: 'section' as const
    })),
    ...deepDives.flatMap((chapter) => [
      {
        href: `/deep-dives/${chapter.slug}`,
        label: chapter.title,
        where: `Chapter ${chapter.number}`,
        kind: 'chapter' as const
      },
      ...headings[chapter.slug].map((heading) => ({
        href: `/deep-dives/${chapter.slug}#${heading.id}`,
        label: heading.text,
        where: chapter.title,
        kind: 'section' as const
      }))
    ]),
    ...records.map((record) => ({
      href: `/records/${record.id}`,
      label: `${record.id}: ${record.title}`,
      where: record.status,
      kind: record.kind
    })),
    ...glossary.flatMap((section) =>
      section.entries.map((entry) => ({
        href: `/glossary#${entry.id}`,
        label: entry.term,
        where: `Glossary · ${section.title}`,
        kind: 'term' as const
      }))
    )
  ];
  return json(entries);
}
