// Fuzzy matching for the command palette. A word matches a text when its
// letters occur in the text in the same order ("rtw" in "Read-your-writes").
// Adjacent letters and letters at the start of a word score higher. Gaps cost
// a little. The tightest match wins.

/** The number of positions from which the first letter is tried. */
const STARTS = 12;

const boundary = (text: string, j: number) => j === 0 || !/[a-z0-9]/i.test(text[j - 1]);

/** A match of one word in a text. */
export interface FuzzyMatch {
  score: number;
  /** The index in the text of each matched letter. */
  positions: number[];
}

/** Rejects a match that scores less than one point for each letter. */
const good = (match: FuzzyMatch | null, word: string) =>
  match && match.score >= word.length ? match : null;

/** Returns the best match of `word` in `text`, or null when there is none. */
export function fuzzy(word: string, text: string): FuzzyMatch | null {
  const w = word.toLowerCase();
  const t = text.toLowerCase();
  if (!w) return { score: 0, positions: [] };
  let best: FuzzyMatch | null = null;
  for (
    let start = t.indexOf(w[0]), tries = 0;
    start >= 0 && tries < STARTS;
    start = t.indexOf(w[0], start + 1), tries++
  ) {
    const positions = [start];
    for (let i = 1, j = start + 1; i < w.length; i++, j++) {
      j = t.indexOf(w[i], j);
      // A later start cannot match either.
      if (j < 0) return good(best, w);
      positions.push(j);
    }
    let score = 0;
    positions.forEach((j, i) => {
      score += 1;
      if (boundary(t, j)) score += 5;
      const prev = positions[i - 1];
      if (i > 0) score += prev === j - 1 ? 6 : -Math.min(5, (j - prev - 1) * 0.5);
    });
    if (start === 0) score += 2;
    if (!best || score > best.score) best = { score, positions };
  }
  return good(best, w);
}
