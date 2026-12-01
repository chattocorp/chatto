/**
 * Makes a heading ID with the rule that GitHub uses for Markdown headings.
 * Anchors that a record writes for GitHub then also work on this site.
 */
export function slug(text: string): string {
  return text
    .trim()
    .toLowerCase()
    .replace(/[^\p{L}\p{N}\s_-]/gu, '')
    .replace(/\s/g, '-');
}
