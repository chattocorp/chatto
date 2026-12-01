// Tests that each repository path that Whatto Chatto links to exists.
//
// A chapter of apps/whatto-chatto links to source files with the `repo:`
// scheme, and the design-system tour lists the source files of each section.
// A pull request that moves or removes such a file does not always select the
// Whatto Chatto CI job, so this test runs with the repository tooling tests,
// which run for each pull request.

import assert from 'node:assert/strict';
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { test } from 'node:test';

const root = path.resolve(import.meta.dirname, '..');
const chapters = path.join(root, 'apps/whatto-chatto/src/content/deep-dives');

test('Whatto Chatto chapters link only to repository paths that exist', () => {
  const files = readdirSync(chapters).filter((file) => file.endsWith('.md'));
  assert.notEqual(files.length, 0, 'no chapter found');
  const missing = files.flatMap((file) => {
    const text = readFileSync(path.join(chapters, file), 'utf8');
    return [...text.matchAll(/\]\(repo:([^)#\s]+)/g)]
      .map((match) => match[1])
      .filter((target) => !existsSync(path.join(root, target)))
      .map((target) => `${file}: ${target}`);
  });
  assert.deepEqual(
    missing,
    [],
    'Correct the link in the chapter, and check that the text of the chapter is still true.'
  );
});

test('the Whatto Chatto design-system tour names only repository paths that exist', () => {
  const tour = readFileSync(path.join(root, 'apps/whatto-chatto/src/lib/design/tour.ts'), 'utf8');
  const targets = [...tour.matchAll(/'(apps\/frontend\/[^']+)'/g)].map((match) => match[1]);
  assert.notEqual(targets.length, 0, 'no source path found');
  assert.deepEqual(
    targets.filter((target) => !existsSync(path.join(root, target))),
    [],
    'Correct the path in the tour, and check that the text of the section is still true.'
  );
});
