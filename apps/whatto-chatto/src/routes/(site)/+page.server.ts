import { glossary } from '$lib/server/glossary';
import { records } from '$lib/server/records';
import { deepDives } from '$lib/server/deep-dives';
import { tourChapters, tourRecords } from '$lib/server/tour';

export function load() {
  return {
    refs: tourRecords(),
    chapters: tourChapters(),
    deepDives,
    counts: {
      adr: records.filter((record) => record.kind === 'adr').length,
      fdr: records.filter((record) => record.kind === 'fdr').length,
      terms: glossary.reduce((sum, section) => sum + section.entries.length, 0)
    }
  };
}
