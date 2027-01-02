// SPDX-FileCopyrightText: 2026 ChattoCorp GmbH
// SPDX-License-Identifier: Apache-2.0

import assert from 'node:assert/strict';
import test from 'node:test';
import { checkBootstrap } from './check-bootstrap.mjs';

// These identifiers come from the local build that failed before rendering:
// a concurrent check used the package version instead of the local build ID.
const html = `<script>
  __sveltekit_l1jnnl = { base: "" };
  const kit = await import("/_app/immutable/entry/start.abc.js");
  kit.init(__sveltekit_l1jnnl);
  const app = await import("/_app/immutable/entry/app.def.js");
</script>`;
const entries = [
  { file: 'entry/start.abc.js', source: 'export { init, start };' },
  { file: 'entry/app.def.js', source: 'export { nodes };' }
];

test('checks the initializer and both entry files without a global client reference', () => {
  checkBootstrap(html, entries);
  assert.throws(
    () =>
      checkBootstrap(html.replace('init(__sveltekit_l1jnnl)', 'init(__sveltekit_other)'), entries),
    /kit.init requires/
  );
  assert.throws(
    () => checkBootstrap(html.replace('kit.init', 'kit.other'), entries),
    /no SvelteKit initializer/
  );
  assert.throws(
    () => checkBootstrap(html, entries.slice(1)),
    /Missing client entries: entry\/start/
  );
});

test('rejects the HTML/client mismatch that prevents SvelteKit startup', () => {
  assert.throws(
    () =>
      checkBootstrap(html, [
        { file: 'chunks/CzYo-pda.js', source: 'if(globalThis.__sveltekit_iljrdk.data){}' }
      ]),
    /CzYo-pda\.js requires __sveltekit_iljrdk, but SPA HTML defines __sveltekit_l1jnnl/
  );
});

test('accepts matching payload references across client chunks', () => {
  assert.doesNotThrow(() =>
    checkBootstrap(html, [
      ...entries,
      { file: 'chunks/client.js', source: 'if(globalThis.__sveltekit_l1jnnl.data){}' },
      { file: 'chunks/remote.js', source: 'const remote=globalThis.__sveltekit_l1jnnl.remote;' }
    ])
  );
});

test('rejects missing HTML payloads and missing client references', () => {
  assert.throws(() => checkBootstrap('<script></script>', []), /HTML has no/);
  assert.throws(() => checkBootstrap(html, []), /Missing client entries/);
});
