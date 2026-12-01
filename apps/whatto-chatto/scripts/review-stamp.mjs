// Writes new review stamps to src/content/review-lock.json.
//
//   pnpm review:stamp the-log-of-facts     one chapter
//   pnpm review:stamp overview realtime    the overview page and one chapter
//   pnpm review:stamp all                  each page
//
// Stamp a page only after you compared it with the records that it names. The
// stamp code needs the Vite module loader, so this script runs it through
// Vitest (see src/lib/server/review.test.ts).
import { spawnSync } from 'node:child_process';

const pages = process.argv.slice(2);
if (!pages.length) {
  console.error('Give the pages to stamp: "overview", chapter slugs, or "all".');
  process.exit(1);
}

const result = spawnSync('vitest', ['--run', 'src/lib/server/review.test.ts'], {
  stdio: 'inherit',
  env: { ...process.env, WHATTO_STAMP: pages.join(',') }
});
process.exit(result.status ?? 1);
