/** What an entry of the search index points at. */
export type SearchKind = 'page' | 'section' | 'chapter' | 'adr' | 'fdr' | 'term';

/** One entry of `search.json`, the index of the command palette. */
export interface SearchEntry {
  href: string;
  /** The text that the palette matches and shows. */
  label: string;
  /** Where the entry is, for example `Glossary · Backend`. */
  where: string;
  kind: SearchKind;
}
