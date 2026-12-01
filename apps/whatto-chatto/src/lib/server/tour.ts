// The records that the overview page names.
import { TOUR_CHAPTERS, TOUR_REFS } from '../tour';
import { deepDives, type DeepDiveSummary } from './deep-dives';
import { records, type RecordSummary } from './records';

/**
 * Returns each record that the overview names, by ID.
 *
 * It throws when the overview names a record that does not exist or that a
 * later record replaced. The build then stops, so the overview cannot give a
 * replaced decision as the reason for current behavior.
 */
export function tourRecords(ids: string[] = TOUR_REFS): Record<string, RecordSummary> {
  const byId = new Map(records.map((record) => [record.id, record]));
  return Object.fromEntries(
    ids.map((id) => {
      const record = byId.get(id);
      if (!record) throw new Error(`The overview names ${id}, but there is no such record.`);
      if (record.tone === 'retired') {
        throw new Error(`The overview names ${id}, but its status is "${record.status}".`);
      }
      return [id, record];
    })
  );
}

/**
 * Returns each chapter that the overview links to, by slug. It throws when
 * the overview links to a chapter that does not exist.
 */
export function tourChapters(slugs: string[] = TOUR_CHAPTERS): Record<string, DeepDiveSummary> {
  const bySlug = new Map(deepDives.map((chapter) => [chapter.slug, chapter]));
  return Object.fromEntries(
    slugs.map((slug) => {
      const chapter = bySlug.get(slug);
      if (!chapter)
        throw new Error(`The overview links to the chapter "${slug}", which does not exist.`);
      return [slug, chapter];
    })
  );
}
